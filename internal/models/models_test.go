package models

import (
	"path/filepath"
	"testing"
)

func TestIsMessyHostDir(t *testing.T) {
	if !isMessyHostDir(filepath.Join("C:", "Users", "T450", "Downloads")) {
		t.Fatal("expected Downloads to be flagged as messy host dir")
	}
	if !isMessyHostDir(filepath.Join("C:", "Users", "T450", "Desktop")) {
		t.Fatal("expected Desktop to be flagged as messy host dir")
	}
	if isMessyHostDir(filepath.Join("C:", "LlamaMeshPortable")) {
		t.Fatal("expected dedicated folder not to be flagged as messy")
	}
}

func TestPortableRootHonorsEnvOverride(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LLAMAMESH_HOME", tmp)
	if got := PortableRoot(); got != tmp {
		t.Fatalf("expected %q, got %q", tmp, got)
	}
}
