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

func TestIsPreloadableLlamaCppAsset(t *testing.T) {
	wantYes := []string{
		"llama-b13435-bin-win-cpu-x64.zip",
		"llama-b13435-bin-win-vulkan-x64.zip",
		"llama-b13435-bin-win-cuda-12.4-x64.zip",
		"llama-b13435-bin-win-rocm-10.0-x64.zip",
		"llama-b13435-bin-win-sycl-x64.zip",
		"llama-b13435-bin-win-openvino-2026.5.1-x64.zip",
		"llama-b13435-bin-win-opencl-adreno-arm64.zip",
		"cudart-llama-bin-win-cuda-12.4-x64.zip",
		"llama-b13435-bin-macos-arm64.tar.gz",
		"llama-b13435-bin-ubuntu-cuda-13.5-x64.tar.gz",
		"llama-b13435-bin-ubuntu-rocm-10.0-x64.tar.gz",
		"llama-b13435-bin-android-arm64.tar.gz",
	}
	for _, n := range wantYes {
		if !IsPreloadableLlamaCppAsset(n) {
			t.Fatalf("expected %s to be preloadable", n)
		}
	}
	wantNo := []string{
		"llama-b13435-ui.tar.gz",
		"llama-b13435-xcframework.zip",
		"SHA256SUMS.txt",
		"llama-b13435-bin-win-cpu-x64.zip.sha256",
	}
	for _, n := range wantNo {
		if IsPreloadableLlamaCppAsset(n) {
			t.Fatalf("expected %s NOT to be preloadable", n)
		}
	}
}
