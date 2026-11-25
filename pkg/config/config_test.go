package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// setup points MAE_HOME and HOME at a temp dir and clears env overrides.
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
	for _, k := range []string{"MAE_PORT", "API_PORT", "MAE_AUTH_TOKEN", "NO_COLOR", "MAE_NO_COLOR", "MAE_PLANNER_THINK", "MAE_THINK_BUDGET_TOKENS", "MAE_MODEL_KEEP_ALIVE", "MAE_NUM_CTX"} {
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

func TestPortPrecedenceAndValidation(t *testing.T) {
	mae := setup(t)
	writeCfg(t, mae, `{"server": {"port": 9000}}`)
	t.Setenv("MAE_PORT", "9100")
	cfg, err := InitConfig()
	if err != nil || cfg.Port != "9100" {
		t.Fatalf("env should beat file: %v %+v", err, cfg.Port)
	}
	for _, bad := range []string{"abc", "0", "70000"} {
		t.Setenv("MAE_PORT", bad)
		if _, err := InitConfig(); err == nil {
			t.Errorf("port %q should be rejected", bad)
		}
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

func TestPlannerThinkAndThinkBudget(t *testing.T) {
	mae := setup(t)
	writeCfg(t, mae, `{}`)
	cfg, err := InitConfig()
	if err != nil || cfg.PlannerThink != PlannerThinkAuto || cfg.ThinkBudget != 0 {
		t.Fatalf("defaults: err=%v planner_think=%q budget=%d, want auto/0", err, cfg.PlannerThink, cfg.ThinkBudget)
	}

	writeCfg(t, mae, `{"planner_think": "ON", "think_budget_tokens": 2048}`)
	cfg, err = InitConfig()
	if err != nil || cfg.PlannerThink != PlannerThinkOn || cfg.ThinkBudget != 2048 {
		t.Fatalf("file values: err=%v planner_think=%q budget=%d, want on/2048", err, cfg.PlannerThink, cfg.ThinkBudget)
	}

	t.Setenv("MAE_PLANNER_THINK", "off")
	t.Setenv("MAE_THINK_BUDGET_TOKENS", "512")
	cfg, err = InitConfig()
	if err != nil || cfg.PlannerThink != PlannerThinkOff || cfg.ThinkBudget != 512 {
		t.Fatalf("env should beat file: err=%v planner_think=%q budget=%d, want off/512", err, cfg.PlannerThink, cfg.ThinkBudget)
	}

	for _, bad := range []string{"yes", "true", "1"} {
		writeCfg(t, mae, `{"planner_think": "`+bad+`"}`)
		t.Setenv("MAE_PLANNER_THINK", "")
		if _, err := InitConfig(); err == nil {
			t.Errorf("file planner_think %q should be rejected", bad)
		}
		t.Setenv("MAE_PLANNER_THINK", bad)
		writeCfg(t, mae, `{}`)
		if _, err := InitConfig(); err == nil {
			t.Errorf("env MAE_PLANNER_THINK=%q should be rejected", bad)
		}
	}
	t.Setenv("MAE_PLANNER_THINK", "")
	t.Setenv("MAE_THINK_BUDGET_TOKENS", "")

	writeCfg(t, mae, `{"think_budget_tokens": -5}`)
	if _, err := InitConfig(); err == nil {
		t.Error("negative think_budget_tokens should be rejected")
	}
	writeCfg(t, mae, `{}`)
	t.Setenv("MAE_THINK_BUDGET_TOKENS", "lots")
	if _, err := InitConfig(); err == nil {
		t.Error("non-numeric MAE_THINK_BUDGET_TOKENS should be rejected")
	}
}

func TestModelKeepAlive(t *testing.T) {
	mae := setup(t)
	writeCfg(t, mae, `{}`)
	cfg, err := InitConfig()
	if err != nil || cfg.ModelKeepAlive != defaultModelKeepAlive {
		t.Fatalf("default: err=%v keep_alive=%q, want %q", err, cfg.ModelKeepAlive, defaultModelKeepAlive)
	}

	writeCfg(t, mae, `{"model_keep_alive": "1h"}`)
	cfg, err = InitConfig()
	if err != nil || cfg.ModelKeepAlive != "1h" {
		t.Fatalf("file value: err=%v keep_alive=%q", err, cfg.ModelKeepAlive)
	}

	t.Setenv("MAE_MODEL_KEEP_ALIVE", "-1")
	cfg, err = InitConfig()
	if err != nil || cfg.ModelKeepAlive != "-1" {
		t.Fatalf("env should beat file: err=%v keep_alive=%q", err, cfg.ModelKeepAlive)
	}

	for _, bad := range []string{"soon", "30", "5m extra"} {
		writeCfg(t, mae, `{"model_keep_alive": "`+bad+`"}`)
		t.Setenv("MAE_MODEL_KEEP_ALIVE", "")
		if _, err := InitConfig(); err == nil {
			t.Errorf("model_keep_alive %q should be rejected", bad)
		}
	}
}

func TestNumCtx(t *testing.T) {
	mae := setup(t)
	writeCfg(t, mae, `{}`)
	cfg, err := InitConfig()
	if err != nil || cfg.NumCtx != 0 {
		t.Fatalf("default: err=%v num_ctx=%d, want 0 (built-in default)", err, cfg.NumCtx)
	}

	writeCfg(t, mae, `{"num_ctx": 8192}`)
	cfg, err = InitConfig()
	if err != nil || cfg.NumCtx != 8192 {
		t.Fatalf("file value: err=%v num_ctx=%d", err, cfg.NumCtx)
	}

	t.Setenv("MAE_NUM_CTX", "4096")
	cfg, err = InitConfig()
	if err != nil || cfg.NumCtx != 4096 {
		t.Fatalf("env should beat file: err=%v num_ctx=%d", err, cfg.NumCtx)
	}

	for _, bad := range []string{"-5", "100"} {
		writeCfg(t, mae, `{"num_ctx": `+bad+`}`)
		t.Setenv("MAE_NUM_CTX", "")
		if _, err := InitConfig(); err == nil {
			t.Errorf("num_ctx %s should be rejected", bad)
		}
	}
	writeCfg(t, mae, `{}`)
	t.Setenv("MAE_NUM_CTX", "abc")
	if _, err := InitConfig(); err == nil {
		t.Error("non-numeric MAE_NUM_CTX should be rejected")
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
