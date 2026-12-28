package localmetrics

import (
	"context"
	"net"
	"testing"
)

func running(m *Manager) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.srv != nil
}

func freeAddr(t *testing.T, host string) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Skipf("cannot listen on %s: %v", host, err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m := NewManager(ctx, testStatus(), nil)
	t.Cleanup(m.Stop)
	return m
}

func TestReconcileAllowsLoopbackByDefault(t *testing.T) {
	t.Setenv(AllowNonLoopbackEnv, "")
	for _, host := range []string{"127.0.0.1", "::1"} {
		t.Run(host, func(t *testing.T) {
			m := newTestManager(t)
			m.Reconcile(true, freeAddr(t, host))
			if !running(m) {
				t.Errorf("metrics server on loopback host %s was not started", host)
			}
		})
	}

	t.Run("localhost", func(t *testing.T) {
		m := newTestManager(t)
		_, port, err := net.SplitHostPort(freeAddr(t, "127.0.0.1"))
		if err != nil {
			t.Fatal(err)
		}
		m.Reconcile(true, net.JoinHostPort("localhost", port))
		if !running(m) {
			t.Errorf("metrics server on localhost was not started")
		}
	})
}

func TestReconcileRefusesNonLoopbackByDefault(t *testing.T) {
	for _, env := range []string{"", "false", "0", "yes please"} {
		t.Run("env="+env, func(t *testing.T) {
			t.Setenv(AllowNonLoopbackEnv, env)
			for _, addr := range []string{":0", "0.0.0.0:0", "[::]:0", "192.168.1.10:9191", "not-an-address"} {
				m := newTestManager(t)
				m.Reconcile(true, addr)
				if running(m) {
					t.Errorf("metrics server on non-loopback address %q was started without opt-in", addr)
				}
			}
		})
	}
}

func TestReconcileRefusalStopsRunningServer(t *testing.T) {
	t.Setenv(AllowNonLoopbackEnv, "")
	m := newTestManager(t)
	m.Reconcile(true, freeAddr(t, "127.0.0.1"))
	if !running(m) {
		t.Fatal("metrics server on loopback was not started")
	}
	m.Reconcile(true, "0.0.0.0:0")
	if running(m) {
		t.Error("switching to a refused non-loopback address left the previous server recorded")
	}
}

func TestReconcileAllowsNonLoopbackWithOptIn(t *testing.T) {
	t.Setenv(AllowNonLoopbackEnv, "true")
	m := newTestManager(t)
	m.Reconcile(true, freeAddr(t, "0.0.0.0"))
	if !running(m) {
		t.Error("metrics server on 0.0.0.0 was not started although opt-in was set")
	}
}
