package binaries

import "testing"

func TestIsNewerVersion(t *testing.T) {
	if !IsNewerVersion("v1.0.9", "1.0.8") {
		t.Fatal("expected v1.0.9 > 1.0.8")
	}
	if IsNewerVersion("v1.0.8", "1.0.8") {
		t.Fatal("expected v1.0.8 not newer than 1.0.8")
	}
	if IsNewerVersion("1.0.7", "1.0.8") {
		t.Fatal("expected 1.0.7 not newer than 1.0.8")
	}
	if !IsNewerVersion("v1.1.0", "1.0.9") {
		t.Fatal("expected v1.1.0 > 1.0.9")
	}
}

func TestExpectedUpdateAssetNameAndMacBundle(t *testing.T) {
	if got := ExpectedUpdateAssetName("darwin", "arm64", true); got != "LlamaMesh-macos-arm64.zip" {
		t.Fatalf("unexpected macOS app asset: %s", got)
	}
	if got := ExpectedUpdateAssetName("windows", "amd64", false); got != "llamamesh-windows-amd64.exe" {
		t.Fatalf("unexpected windows asset: %s", got)
	}
	app, ok := DetectMacAppBundle("/Applications/LlamaMesh.app/Contents/MacOS/llamamesh")
	if !ok || app != "/Applications/LlamaMesh.app" {
		t.Fatalf("expected /Applications/LlamaMesh.app, got %q (%v)", app, ok)
	}
}
