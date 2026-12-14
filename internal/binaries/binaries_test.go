package binaries

import "testing"

func TestSelectBestAssetAcrossPlatforms(t *testing.T) {
	assets := []GithubReleaseAsset{
		{Name: "llama-b5000-bin-win-cpu-x64.zip"},
		{Name: "llama-b5000-bin-win-vulkan-x64.zip"},
		{Name: "llama-b5000-bin-win-cuda-cu12.4-x64.zip"},
		{Name: "llama-b5000-bin-macos-arm64.zip"},
		{Name: "llama-b5000-bin-macos-x64.zip"},
		{Name: "llama-b5000-bin-ubuntu-vulkan-x64.zip"},
		{Name: "llama-b5000-bin-ubuntu-x64.zip"},
	}

	win := SelectBestAsset(assets, "windows", "amd64", "")
	if win == nil || win.Name != "llama-b5000-bin-win-vulkan-x64.zip" {
		t.Fatalf("expected win-vulkan-x64, got %+v", win)
	}

	mac := SelectBestAsset(assets, "darwin", "arm64", "")
	if mac == nil || mac.Name != "llama-b5000-bin-macos-arm64.zip" {
		t.Fatalf("expected macos-arm64, got %+v", mac)
	}

	lin := SelectBestAsset(assets, "linux", "amd64", "")
	if lin == nil || lin.Name != "llama-b5000-bin-ubuntu-vulkan-x64.zip" {
		t.Fatalf("expected ubuntu-vulkan-x64, got %+v", lin)
	}
}
