package podman

import (
	"reflect"
	"testing"
)

func TestInstallCommand(t *testing.T) {
	name, args := installCommand("darwin")
	if name != "sh" || !reflect.DeepEqual(args, []string{"-c", "brew install podman"}) {
		t.Fatalf("darwin: expected brew install, got %s %v", name, args)
	}

	name, args = installCommand("linux")
	if name != "sh" || !reflect.DeepEqual(args, []string{"-c", "sudo apt-get update && sudo apt-get install -y podman"}) {
		t.Fatalf("linux: expected apt-get install, got %s %v", name, args)
	}
}

func TestStartupCommands(t *testing.T) {
	darwin := startupCommands("darwin", "/opt/homebrew/bin/podman")
	wantDarwin := [][]string{
		{"/opt/homebrew/bin/podman", "machine", "init"},
		{"/opt/homebrew/bin/podman", "machine", "start"},
	}
	if !reflect.DeepEqual(darwin, wantDarwin) {
		t.Fatalf("darwin: expected podman machine init+start (no systemctl), got %v", darwin)
	}
	for _, c := range darwin {
		for _, arg := range c {
			if arg == "systemctl" {
				t.Fatalf("darwin: systemctl must not be used on macOS, got %v", c)
			}
		}
	}

	linux := startupCommands("linux", "/usr/bin/podman")
	wantLinux := [][]string{
		{"systemctl", "--user", "start", "podman.socket"},
		{"/usr/bin/podman", "machine", "start"},
	}
	if !reflect.DeepEqual(linux, wantLinux) {
		t.Fatalf("linux: unexpected startup commands, got %v", linux)
	}
}
