package ollama

import "testing"

func TestParseParamCount(t *testing.T) {
	cases := map[string]float64{
		"4B":      4,
		"12.2B":   12.2,
		"500M":    0.5,
		"8b":      8,
		" 7b ":    7,
		"":        999,
		"garbage": 999,
		"1.5T":    999, // unsupported suffix falls back to heavy
	}
	for in, want := range cases {
		if got := parseParamCount(in); got != want {
			t.Errorf("parseParamCount(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestQuantMultiplier(t *testing.T) {
	cases := map[string]float64{
		"Q2_K":   0.35,
		"IQ2_XS": 0.35,
		"Q4_K_M": 0.55,
		"IQ4_XS": 0.55,
		"Q5_K_M": 0.68,
		"Q8_0":   1.05,
		"FP8":    1.05,
		"FP16":   2.00,
		"F16":    2.00,
		"Q6_K":   0.60, // default
		"":       0.60,
	}
	for in, want := range cases {
		if got := quantMultiplier(in); got != want {
			t.Errorf("quantMultiplier(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestEstimateModelMB(t *testing.T) {
	if got := EstimateModelMB(5000, "70B", "Q8_0"); got != 5000 {
		t.Fatalf("reported VRAM wins: %d", got)
	}
	// 4B * 0.55 * 1024 = 2252.8 -> 2252
	if got := EstimateModelMB(0, "4B", "Q4_K_M"); got != 2252 {
		t.Fatalf("estimate = %d, want 2252", got)
	}
	// unknown params are treated as huge (999B)
	if got := EstimateModelMB(0, "", "Q4_K_M"); got >= 1_000_000 {
		t.Fatalf("unknown params should still be finite: %d", got)
	}
}

func TestEstimateKVMB(t *testing.T) {
	// 35B Q4 at 16k ctx: 35 * 22KB/token * 16384 * 0.55 / 1024 ≈ 6.9GB
	got := EstimateKVMB("35B", "Q4_K_M", 16384)
	if got < 5000 || got > 9000 {
		t.Fatalf("EstimateKVMB(35B,Q4,16k) = %d MB, want ~5-9GB", got)
	}
	// smaller context shrinks the reserve roughly linearly
	small := EstimateKVMB("35B", "Q4_K_M", 2048)
	if small == 0 || small > got/4 {
		t.Fatalf("EstimateKVMB at 2k ctx = %d, want small positive (< 1/4 of 16k)", small)
	}
	// unknown params or zero ctx: no estimate
	if EstimateKVMB("", "Q4_K_M", 16384) != 0 || EstimateKVMB("35B", "Q4_K_M", 0) != 0 {
		t.Fatal("unknown params / zero ctx must return 0")
	}
}

func TestSetKeepAlive(t *testing.T) {
	c := NewClient()
	if c.keepAlive != nil {
		t.Fatal("default must be nil (server default)")
	}
	c.SetKeepAlive("30m")
	if c.keepAlive != "30m" {
		t.Fatalf("keepAlive = %v, want \"30m\"", c.keepAlive)
	}
	c.SetKeepAlive("-1")
	if c.keepAlive != -1 {
		t.Fatalf("keepAlive = %v, want -1 (forever)", c.keepAlive)
	}
	c.SetKeepAlive("")
	if c.keepAlive != nil {
		t.Fatalf("empty must reset to nil, got %v", c.keepAlive)
	}
}
