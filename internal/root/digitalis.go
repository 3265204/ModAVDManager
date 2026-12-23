package root

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Digitalis is a Linux SDK product built separately from the Google Play image.
// Keep the directories distinct even when the local image has AOSP's default tag.
const (
	DigitalisImageDir  = "system-images/android-37.0/digitalis/x86_64"
	DigitalisImageName = "系统镜像 Android 37.0 Digitalis x86_64"
)

// DigitalisInstalled checks the SDK metadata, not the contents of the guest
// filesystem. The workload runner also checks the loaded product after boot.
func (r *Root) DigitalisInstalled() bool {
	if !CurrentPlatform().Linux() {
		return false
	}
	sdk := r.RuntimeSDK()
	dir := filepath.Join(sdk, DigitalisImageDir)
	image := SDKComponent{KeyFiles: append(nextImageStatusFiles(), "source.properties", "build.prop")}
	if !image.Complete(dir) || sharedSystemImage(sdk) {
		return false
	}
	src, err := ReadFileShared(filepath.Join(dir, "source.properties"))
	if err != nil {
		return false
	}
	build, err := ReadFileShared(filepath.Join(dir, "build.prop"))
	if err != nil {
		return false
	}
	one := func(data []byte, key string) string {
		if values := propertyValues(data, key); len(values) == 1 {
			return values[0]
		}
		return ""
	}
	abi := strings.Split(one(build, "ro.product.cpu.abilist64"), ",")
	return one(src, "AndroidVersion.ApiLevel") == "37.0" &&
		one(src, "SystemImage.Abi") == "x86_64" &&
		one(src, "SystemImage.TagId") == "default" &&
		one(build, "ro.build.version.sdk") == "37" &&
		one(build, "ro.dalvik.vm.native.bridge") == "libberberis_arm64.so" &&
		one(build, "ro.dalvik.vm.isa.arm64") == "x86_64" &&
		abi[0] == "x86_64" && slices.Contains(abi, "arm64-v8a")
}

// A directory symlink or a hard link to system.img can make separate metadata
// describe the same partition. Neither product can safely claim that image.
func sharedSystemImage(sdk string) bool {
	digitalis, err := os.Stat(filepath.Join(sdk, DigitalisImageDir, "system.img"))
	if err != nil {
		return false
	}
	play, err := os.Stat(filepath.Join(sdk, NextSystemImageTarget(), "system.img"))
	return err == nil && os.SameFile(play, digitalis)
}

// DigitalisConflict reports whether a Linux SDK maps both products to one partition.
func (r *Root) DigitalisConflict() bool {
	return CurrentPlatform().Linux() && sharedSystemImage(r.RuntimeSDK())
}

// PlayImageInstalled checks the Play directory independently of the selected product.
func (r *Root) PlayImageInstalled() bool {
	c := NextSystemImageComponent()
	sdk := r.RuntimeSDK()
	return c.Present(c.Dir(sdk)) && (!CurrentPlatform().Linux() || !sharedSystemImage(sdk))
}

// UseDigitalis selects an image only for a new instance and the SDK status.
// A partial, inaccessible or broken Play installation must never change that choice.
func (r *Root) UseDigitalis() bool {
	if !CurrentPlatform().Linux() {
		return false
	}
	sdk := r.RuntimeSDK()
	_, err := os.Lstat(filepath.Join(sdk, filepath.Dir(NextSystemImageTarget())))
	if !os.IsNotExist(err) {
		return false
	}
	_, err = os.Lstat(filepath.Join(sdk, DigitalisImageDir))
	return err == nil
}
