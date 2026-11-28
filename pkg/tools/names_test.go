package tools

import (
	"reflect"
	"testing"
)

func TestCleanTools(t *testing.T) {
	if got := CleanTools([]string{" a ", "a", "", "b"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
	// "*" anywhere collapses the whole list
	if got := CleanTools([]string{"read_file", "*", "write_file"}); !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("wildcard got %v", got)
	}
	if got := CleanTools(nil); len(got) != 0 {
		t.Fatalf("nil input = %v", got)
	}
}

func TestMCPServers(t *testing.T) {
	got := MCPServers([]string{"fs__read", "fs__write", "gh__search", "read_file"})
	if !reflect.DeepEqual(got, []string{"fs", "gh"}) {
		t.Fatalf("got %v", got)
	}
	if got := MCPServers([]string{"read_file"}); len(got) != 0 {
		t.Fatalf("no MCP names = %v", got)
	}
	// "__x" at position 0 is not a server prefix
	if got := MCPServers([]string{"__weird"}); len(got) != 0 {
		t.Fatalf("leading separator = %v", got)
	}
}

func TestBuiltinNames(t *testing.T) {
	got := BuiltinNames([]string{"fs__read", "read_file", "gh__search", "run_code"})
	if !reflect.DeepEqual(got, []string{"read_file", "run_code"}) {
		t.Fatalf("got %v", got)
	}
}

func TestIsMCP(t *testing.T) {
	if !isMCP("fs__read") || isMCP("read_file") {
		t.Fatal("isMCP wrong")
	}
}
