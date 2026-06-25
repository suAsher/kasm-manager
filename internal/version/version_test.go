package version

import "testing"

func TestInfoUsesDevelopmentDefaults(t *testing.T) {
	got := Info()
	if got.Version != "dev" || got.Commit != "unknown" {
		t.Fatalf("unexpected defaults: %#v", got)
	}
}
