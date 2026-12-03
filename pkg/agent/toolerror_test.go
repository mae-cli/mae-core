package agent

import "testing"

func TestParseToolError(t *testing.T) {
	tests := []struct {
		in     string
		reason string
		failed bool
	}{
		{"error: boom", "boom", true},
		{"error: ", "", true},
		{"all good", "", false},
		{"an error: inside", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		reason, failed := ParseToolError(tt.in)
		if reason != tt.reason || failed != tt.failed {
			t.Errorf("ParseToolError(%q) = (%q, %v), want (%q, %v)",
				tt.in, reason, failed, tt.reason, tt.failed)
		}
	}
}

func TestToolErrorRoundTrip(t *testing.T) {
	reason, failed := ParseToolError(FormatToolError("boom"))
	if !failed || reason != "boom" {
		t.Fatalf("round trip = (%q, %v)", reason, failed)
	}
}
