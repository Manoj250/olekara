// Package service holds what every service does at startup.
package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var ErrConfig = errors.New("bad config")

// Env collects every bad setting, so one start reports them all.
type Env struct {
	lookup   func(string) (string, bool)
	failures []error
}

func NewEnv(lookup func(string) (string, bool)) *Env { return &Env{lookup: lookup} }

// Text treats an empty fallback as "this setting is required".
func (e *Env) Text(name, fallback string) string {
	value, ok := e.lookup(name)
	if !ok {
		value = fallback
	}
	if value == "" {
		e.Fail(name, "is required")
	}

	return value
}

func (e *Env) List(name, fallback string) []string {
	return strings.Split(e.Text(name, fallback), ",")
}

func (e *Env) Number(name string, fallback int) int {
	value, err := strconv.Atoi(e.Text(name, strconv.Itoa(fallback)))
	if err != nil || value < 1 {
		e.Fail(name, "must be a positive number")
	}

	return value
}

func (e *Env) Duration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(e.Text(name, fallback.String()))
	if err != nil || value <= 0 {
		e.Fail(name, "must be a positive duration")
	}

	return value
}

// Fail never repeats the value, which may be a secret.
func (e *Env) Fail(name, problem string) {
	e.failures = append(e.failures, fmt.Errorf("%w: %s %s", ErrConfig, name, problem))
}

func (e *Env) Err() error { return errors.Join(e.failures...) }
