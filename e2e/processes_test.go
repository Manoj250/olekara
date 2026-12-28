package e2e_test

import (
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

const (
	startTimeout = 30 * time.Second
	// Above what killedWriter sends, so that only floodedChat reaches it.
	sendsPerWindow = 400
	serviceKey     = "e2e-service-key"
	metricsKey     = "e2e-metrics-key"
)

// deployment runs every service as its own process; only the stores behind them are fakes.
type deployment struct {
	binaries map[string]string
	env      map[string]string
	// restartRedis drops every connection, and returns once Redis is back.
	restartRedis func() error
	writer       *exec.Cmd
	iam          string
	gateway      string
	pods         []string
	ops          map[string][]string
}

func deploy(t *testing.T) *deployment {
	t.Helper()
	d := &deployment{binaries: build(t), ops: map[string][]string{}}
	internal := freeAddress(t)
	d.env = map[string]string{
		"IAM_URL": "http://" + internal, "SERVICE_API_KEY": serviceKey, "METRICS_API_KEY": metricsKey,
		"ALLOWED_ORIGINS": "//localhost", "RELEASE_DISTRIBUTION": "none",
		"SENDS_PER_WINDOW": strconv.Itoa(sendsPerWindow),
	}
	if os.Getenv("TEST_KAFKA_BROKERS") == "" {
		d.useFakeStores(t)
	} else {
		d.useRealStores(t)
	}
	d.iam, d.gateway = freeAddress(t), freeAddress(t)
	d.start(t, "iam", map[string]string{"ADDRESS": d.iam, "INTERNAL_ADDRESS": internal})
	d.start(t, "receipt-writer", nil)
	d.start(t, "api-gateway", map[string]string{"ADDRESS": d.gateway})
	for range 2 {
		pod := freeAddress(t)
		_, port, _ := net.SplitHostPort(pod)
		d.start(t, "ws-gateway", map[string]string{"PORT": port})
		d.pods = append(d.pods, pod)
	}
	d.startWriter(t)
	for _, address := range append(d.pods, d.iam, internal, d.gateway) {
		awaitListener(t, address)
	}

	return d
}

func (d *deployment) startWriter(t *testing.T) {
	t.Helper()
	d.writer = d.start(t, "message-writer", nil)
}

func (d *deployment) start(t *testing.T, name string, extra map[string]string) *exec.Cmd {
	t.Helper()
	command := exec.CommandContext(t.Context(), d.binaries[name])
	if name == "ws-gateway" {
		command.Args = append(command.Args, "start")
	}
	settings := maps.Clone(d.env)
	maps.Copy(settings, extra)
	settings["OPS_ADDRESS"] = freeAddress(t)
	d.ops[name] = append(d.ops[name], settings["OPS_ADDRESS"])
	command.Env = os.Environ()
	for key, value := range settings {
		command.Env = append(command.Env, key+"="+value)
	}
	log, err := os.CreateTemp(t.TempDir(), name)
	must(t, err)
	command.Stdout, command.Stderr = log, log
	must(t, command.Start())
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
		if t.Failed() {
			_, _ = log.Seek(0, io.SeekStart)
			lines, _ := io.ReadAll(log)
			t.Logf("%s:\n%s", name, lines)
		}
		_ = log.Close()
	})

	return command
}

func build(t *testing.T) map[string]string {
	t.Helper()
	out := t.TempDir()
	binaries := map[string]string{"ws-gateway": filepath.Join(out, "release/bin/ws_gateway")}
	release := exec.CommandContext(t.Context(),
		"mix", "release", "--quiet", "--path", filepath.Join(out, "release"))
	release.Dir, release.Env = "../ws-gateway", append(os.Environ(), "MIX_ENV=prod")
	names := []string{"iam", "api-gateway", "message-writer", "receipt-writer"}
	commands := make([]*exec.Cmd, len(names), len(names)+1)
	for i, name := range names {
		binaries[name] = filepath.Join(out, name)
		commands[i] = exec.CommandContext(t.Context(), "go", "build", "-o", binaries[name], ".")
		commands[i].Dir = "../" + name
	}
	commands = append(commands, release)
	results := make(chan error, len(commands))
	for _, command := range commands {
		go func() {
			output, err := command.CombinedOutput()
			if err != nil {
				err = errors.New(command.Dir + ": " + string(output))
			}
			results <- err
		}()
	}
	for range commands {
		must(t, <-results)
	}

	return binaries
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	must(t, err)
	must(t, listener.Close())

	return listener.Addr().String()
}

func awaitListener(t *testing.T, address string) {
	t.Helper()
	for deadline := time.Now().Add(startTimeout); time.Now().Before(deadline); {
		if conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", address); err == nil {
			_ = conn.Close()

			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("nothing listens on %s", address)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
