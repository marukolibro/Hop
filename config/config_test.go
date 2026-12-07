package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInstance(t *testing.T) {
	cases := []struct {
		name     string
		env      string
		devBuild bool
		want     Instance
		wantErr  bool
	}{
		{name: "default release", devBuild: false, want: Release},
		{name: "default dev", devBuild: true, want: Development},
		{name: "override dev on release build", env: "dev", devBuild: false, want: Development},
		{name: "override dev mixed case", env: " DEV ", devBuild: false, want: Development},
		{name: "override release", env: "release", devBuild: true, want: Release},
		{name: "whitespace only rejected", env: "   ", devBuild: false, wantErr: true},
		{name: "unknown value rejected", env: "staging", devBuild: false, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envInstance, tc.env)
			got, err := ResolveInstance(tc.devBuild)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ResolveInstance(%v) with %q = %+v, want error", tc.devBuild, tc.env, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveInstance(%v) with %q error: %v", tc.devBuild, tc.env, err)
			}
			if got != tc.want {
				t.Fatalf("ResolveInstance(%v) with %q = %+v, want %+v", tc.devBuild, tc.env, got, tc.want)
			}
		})
	}
}

func TestLoadAppDirOverride(t *testing.T) {
	tmp := t.TempDir()
	fakeCore := filepath.Join(tmp, "mihomo")
	if err := os.WriteFile(fakeCore, []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envMihomoBinary, fakeCore)

	t.Run("allowed on development", func(t *testing.T) {
		override := filepath.Join(tmp, "custom-dev")
		t.Setenv(envAppDir, override)
		cfg, err := Load(Development, filepath.Join(tmp, "config"), filepath.Join(tmp, "res"))
		if err != nil {
			t.Fatalf("Load(Development) error: %v", err)
		}
		if cfg.AppDir != override {
			t.Fatalf("AppDir = %q, want %q", cfg.AppDir, override)
		}
	})

	t.Run("rejected on release", func(t *testing.T) {
		t.Setenv(envAppDir, filepath.Join(tmp, "custom-rel"))
		if _, err := Load(Release, filepath.Join(tmp, "config"), filepath.Join(tmp, "res")); err == nil {
			t.Fatal("Load(Release) with HOP_APP_DIR succeeded, want error")
		}
	})

	t.Run("rejected when relative", func(t *testing.T) {
		t.Setenv(envAppDir, "relative/hop-dev")
		if _, err := Load(Development, filepath.Join(tmp, "config"), filepath.Join(tmp, "res")); err == nil {
			t.Fatal("Load(Development) with relative HOP_APP_DIR succeeded, want error")
		}
	})
}
