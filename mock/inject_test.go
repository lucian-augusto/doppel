package mock

import (
	"fmt"
	"strings"
	"testing"
)

// Greeter is the interface implemented by the greeter test mock.
type Greeter interface {
	Greet(name string, times int) (string, error)
}

// Store is a second interface, with no registered mock.
type Store interface{ Get(key string) string }

func init() { Register[Greeter](newGreeter) }

func TestRegisterPanics(t *testing.T) {
	tests := []struct {
		name string
		reg  func()
		want string
	}{
		{"not an interface", func() { Register[int](newGreeter) }, "int is not an interface"},
		{"does not implement", func() { Register[Store](newGreeter) }, "*mock.greeter does not implement mock.Store"},
		{"duplicate", func() { Register[Greeter](newGreeter) }, "already registered to *mock.greeter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), tt.want) {
					t.Errorf("recover() = %v, want %q", r, tt.want)
				}
			}()
			tt.reg()
		})
	}
}
