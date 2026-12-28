package updater

import (
	"testing"

	v "github.com/hashicorp/go-version"
)

func TestShouldUpdateSkipsForkBuilds(t *testing.T) {
	tests := []struct {
		name           string
		currentVersion string
		updateVersion  string
		forceUpdate    bool
		want           bool
	}{
		{name: "fork build ignores newer upstream patch", currentVersion: "0.86.0-ktn.1", updateVersion: "0.86.1", want: false},
		{name: "fork build ignores newer upstream minor", currentVersion: "0.86.0-ktn.1", updateVersion: "0.87.0", want: false},
		{name: "fork build ignores forced upstream update", currentVersion: "0.86.0-ktn.1", updateVersion: "0.87.0", forceUpdate: true, want: false},
		{name: "fork build with leading v", currentVersion: "v0.86.0-ktn.2", updateVersion: "0.87.0", want: false},
		{name: "upstream build still updates", currentVersion: "0.86.0", updateVersion: "0.86.1", want: true},
		{name: "upstream prerelease still updates", currentVersion: "0.86.0-rc.1", updateVersion: "0.87.0", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Manager{currentVersion: tt.currentVersion}
			got := m.shouldUpdate(v.Must(v.NewVersion(tt.updateVersion)), tt.forceUpdate)
			if got != tt.want {
				t.Errorf("shouldUpdate(%s) with current %s = %v, want %v", tt.updateVersion, tt.currentVersion, got, tt.want)
			}
		})
	}
}
