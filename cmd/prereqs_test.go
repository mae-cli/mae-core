package cmd

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func stubPrereqs(t *testing.T, lp func(string) (string, error), ollamaOK, podmanOK bool) {
	t.Helper()
	oldLP, oldOR, oldOE, oldOW := lookPath, ollamaRunning, ollamaEnsure, ollamaWait
	oldPR, oldPE, oldPER := podmanRunning, podmanEnsure, podmanEnsureRun
	lookPath = lp
	ollamaRunning = func() bool { return ollamaOK }
	ollamaEnsure = func() (string, error) { return "/usr/bin/ollama", nil }
	ollamaWait = func(context.Context, time.Duration) error { return nil }
	podmanRunning = func() bool { return podmanOK }
	podmanEnsure = func() (string, error) { return "/usr/bin/podman", nil }
	podmanEnsureRun = func(string, ...string) error { return nil }
	t.Cleanup(func() {
		lookPath, ollamaRunning, ollamaEnsure, ollamaWait = oldLP, oldOR, oldOE, oldOW
		podmanRunning, podmanEnsure, podmanEnsureRun = oldPR, oldPE, oldPER
	})
}

func TestPrereqsHeadlessFailsFastWithoutOllama(t *testing.T) {
	stubPrereqs(t, func(string) (string, error) { return "", errors.New("not found") }, false, false)
	err := ensurePrereqs(context.Background(), &cobra.Command{}, false)
	if err == nil || !strings.Contains(err.Error(), "ollama") {
		t.Fatalf("headless run without ollama must fail with instructions, got: %v", err)
	}
}

func TestPrereqsHeadlessWarnsOnlyOnMissingPodman(t *testing.T) {
	stubPrereqs(t, func(name string) (string, error) {
		if name == "ollama" {
			return "/usr/bin/ollama", nil
		}
		return "", errors.New("not found")
	}, true, false)
	if err := ensurePrereqs(context.Background(), &cobra.Command{}, false); err != nil {
		t.Fatalf("headless run without podman is warn-only, got: %v", err)
	}
}

func TestPrereqsAllPresent(t *testing.T) {
	stubPrereqs(t, func(string) (string, error) { return "/usr/bin/x", nil }, true, true)
	if err := ensurePrereqs(context.Background(), &cobra.Command{}, true); err != nil {
		t.Fatalf("all prereqs present must pass, got: %v", err)
	}
}

func TestPrereqsInteractiveDeclineFails(t *testing.T) {
	stubPrereqs(t, func(string) (string, error) { return "", errors.New("not found") }, false, false)
	cmd := &cobra.Command{}
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetErr(io.Discard)
	err := ensurePrereqs(context.Background(), cmd, true)
	if err == nil || !strings.Contains(err.Error(), "ollama") {
		t.Fatalf("declining the install prompt must return the manual instructions, got: %v", err)
	}
}
