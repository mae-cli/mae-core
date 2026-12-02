package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// points MAE_HOME and HOME at a temp dir and clears env overrides.
func setup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	mae := filepath.Join(home, ".mae")
	if err := os.MkdirAll(mae, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("MAE_HOME", mae)
	for _, k := range []string{"MAE_AUTH_TOKEN", "NO_COLOR", "MAE_NO_COLOR"} {
		t.Setenv(k, "")
	}
	return mae
}

func writeCfg(t *testing.T, mae, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(mae, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMalformedAndUnknownKeysFail(t *testing.T) {
	cases := map[string]string{
		"malformed":      `{"server": {`,
		"unknown key":    `{"server": {"prot": 9000}}`,
		"legacy flat":    `{"allowed_root": "/x", "port": 50051}`,
		"trailing data":  `{} {}`,
		"future version": `{"version": 99}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			mae := setup(t)
			writeCfg(t, mae, body)
			if _, err := InitConfig(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestSyntaxErrorReportsLineColumn(t *testing.T) {
	mae := setup(t)
	// trailing comma inside an array: invalid character ']' after array element
	writeCfg(t, mae, "{\n  \"mcp_servers\": [\n    {\"name\": \"fetch\", \"command\": \"x\"},\n  ]\n}")
	_, err := InitConfig()
	if err == nil {
		t.Fatal("expected a parse error")
	}
	if !strings.Contains(err.Error(), "line 4, column 4") {
		t.Fatalf("error should pinpoint line 4, got: %v", err)
	}
}

func TestDirsAre0700_TightenOldInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits")
	}
	mae := setup(t)
	if err := os.Chmod(mae, 0o755); err != nil { // simulate pre-fix install
		t.Fatal(err)
	}
	if _, err := InitConfig(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{mae, filepath.Join(mae, "data"), filepath.Join(mae, "logs")} {
		fi, err := os.Stat(d)
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: mode %v err %v, want 0700", d, fi.Mode().Perm(), err)
		}
	}
}

func TestFilePermissionChecks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mode bits")
	}
	mae := setup(t)
	cfgPath := filepath.Join(mae, "config.json")
	writeCfg(t, mae, `{}`)
	if err := os.Chmod(cfgPath, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := InitConfig(); err == nil {
		t.Error("world-writable config.json must be rejected")
	}
	_ = os.Chmod(cfgPath, 0o600)

	sec := filepath.Join(mae, "secrets.json")
	if err := os.WriteFile(sec, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitConfig(); err == nil {
		t.Error("world-readable secrets.json must be rejected")
	}
}

func TestMaeHomeMustBeAbsolute(t *testing.T) {
	setup(t)
	t.Setenv("MAE_HOME", "relative/path")
	if _, err := InitConfig(); err == nil {
		t.Fatal("relative MAE_HOME must fail")
	}
}
