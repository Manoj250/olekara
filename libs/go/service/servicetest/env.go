// Package servicetest gives tests an environment of their own.
package servicetest

import "github.com/Manoj250/olekara/libs/go/service"

func Env(values map[string]string) *service.Env {
	return service.NewEnv(func(name string) (string, bool) {
		value, ok := values[name]

		return value, ok
	})
}
