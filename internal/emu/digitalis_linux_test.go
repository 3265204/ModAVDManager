package emu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modavd/internal/avd"
	"modavd/internal/components"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/instsettings"
	"modavd/internal/root"
)

const digitalisSource = "AndroidVersion.ApiLevel=37.0\nSystemImage.Abi=x86_64\nSystemImage.TagId=default\nPkg.Revision=6\n"
const digitalisProperties = "ro.build.version.sdk=37\nro.dalvik.vm.native.bridge=libberberis_arm64.so\nro.dalvik.vm.isa.arm64=x86_64\nro.product.cpu.abilist64=x86_64,arm64-v8a\n"

func putImageFiles(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"system.img", "vendor.img", "ramdisk.img", "kernel-ranchu", "encryptionkey.img"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("image"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func digitalisTestRoot(t *testing.T) (*Manager, string) {
	t.Helper()
	if !root.CurrentPlatform().Linux() {
		t.Skip("Linux x64 SDK only")
	}
	m := bootTestManager(t)
	dir := filepath.Join(m.Root.RuntimeSDK(), root.DigitalisImageDir)
	putImageFiles(t, dir)
	for file, data := range map[string]string{"build.prop": digitalisProperties, "source.properties": digitalisSource} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return m, dir
}

func TestDigitalisProductIdentity(t *testing.T) {
	for _, tc := range []struct{ name, file, data string }{
		{"no-system", "system.img", ""},
		{"no-key", "encryptionkey.img", ""},
		{"arm-host", "source.properties", strings.Replace(digitalisSource, "x86_64", "arm64-v8a", 1)},
		{"wrong-api", "source.properties", strings.Replace(digitalisSource, "37.0", "36.0", 1)},
		{"play", "source.properties", strings.Replace(digitalisSource, "default", "google_apis_playstore", 1)},
		{"other-bridge", "build.prop", strings.Replace(digitalisProperties, "libberberis_arm64.so", "libndk_translation.so", 1)},
		{"no-arm-abi", "build.prop", strings.Replace(digitalisProperties, ",arm64-v8a", "", 1)},
		{"duplicate", "build.prop", digitalisProperties + "ro.dalvik.vm.native.bridge=0\n"},
		{"wrong-isa", "build.prop", strings.Replace(digitalisProperties, "isa.arm64=x86_64", "isa.arm64=arm64", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := digitalisTestRoot(t)
			if err := os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			if m.Root.DigitalisInstalled() || m.Root.ImageChoice(true).Satisfied() {
				t.Fatal("accepted an incomplete or incompatible product")
			}
		})
	}
}

func TestDigitalisCreationAndImageIsolation(t *testing.T) {
	m, dir := digitalisTestRoot(t)
	r := m.Root
	if !r.UseDigitalis() || !r.ImageChoice(true).Next || r.ImageChoice(false).Satisfied() {
		t.Fatal("image choice and engine availability disagree")
	}
	imageStatus := func() root.ComponentStatus {
		for _, c := range r.EngineComponents(root.NextEngineName) {
			if c.ID == "system-image" {
				return c
			}
		}
		t.Fatal("no image row")
		return root.ComponentStatus{}
	}
	if c := imageStatus(); c.Name != root.DigitalisImageName || !c.Installed || c.Version != "6" {
		t.Fatalf("unexpected image status: %+v", c)
	}
	create := func(i int) *avd.Instance {
		t.Helper()
		if _, err := m.Create(t.Context(), CreateRequest{Index: &i, filesOnly: true}); err != nil {
			t.Fatal(err)
		}
		in, err := m.instance(i)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	d := create(1)
	if d.Engine != engine.Next || !d.VisibleOnHost() || d.NextPlay() || d.LegacyNext() ||
		filepath.Clean(d.Config.Value("image.sysdir.1")) != root.DigitalisImageDir || d.Config.Value("PlayStore.enabled") != "no" {
		t.Fatalf("unexpected Digitalis instance %+v", d)
	}
	for _, key := range []string{"tag.id", "hw.cpu.arch", "abi.type", "PlayStore.enabled", "target", "trampoline.force_version", "image.sysdir.1"} {
		v := d.Config.Value(key)
		d.Config.Set(key, "foreign")
		if d.VisibleOnHost() {
			t.Fatalf("accepted a foreign %s", key)
		}
		d.Config.Set(key, v)
	}
	stockDir := filepath.Join(r.RuntimeSDK(), root.NextSystemImageTarget())
	if err := os.MkdirAll(stockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if r.UseDigitalis() || imageStatus().Installed {
		t.Fatal("a partial Play install must not silently select another product")
	}
	var hasOriginal bool
	for _, c := range m.launchComponents(d) {
		if c.ID == "system-image" {
			hasOriginal = c.Name == root.DigitalisImageName && c.Installed
		}
	}
	if !hasOriginal {
		t.Fatal("partial Play installation blocked an existing Digitalis instance")
	}
	putImageFiles(t, stockDir)
	if c := imageStatus(); !c.Installed || c.Name != root.NextSystemImageName {
		t.Fatalf("Play precedence: %+v", c)
	}
	stock := create(2)
	if !d.Digitalis() || stock.Digitalis() || !stock.NextPlay() || stock.Config.Value("PlayStore.enabled") != "yes" || !d.VisibleOnHost() {
		t.Fatal("installing Play affected an existing AVD or failed to take precedence")
	}
	conflict := func(in *avd.Instance, key, bad string) {
		t.Helper()
		original := in.Config.Value(key)
		in.Config.Set(key, bad)
		err := requireBootableEngine(in)
		if in.VisibleOnHost() || errs.CodeOf(err) != errs.Unsupported || !strings.Contains(err.Error(), "config.ini") {
			t.Fatalf("expected an image conflict for %s=%s, got %v", key, bad, err)
		}
		in.Config.Set(key, original)
	}
	conflict(d, "image.sysdir.1", root.NextSystemImageTarget())
	conflict(d, "image.sysdir.1", "link/../"+root.DigitalisImageDir)
	conflict(d, "image.sysdir.2", root.NextSystemImageTarget())
	conflict(stock, "image.sysdir.1", root.DigitalisImageDir)
	conflict(stock, "image.sysdir.1", "link/../"+root.NextSystemImageTarget())
	conflict(stock, "image.sysdir.2", root.DigitalisImageDir)
	conflict(stock, "image.sysdir.2", "link/../"+root.NextSystemImageTarget())
	// A manually disabled Play UI does not change the system partition.
	stock.Config.Set("PlayStore.enabled", "no")
	if !stock.VisibleOnHost() || !stock.NextPlay() || stock.Digitalis() {
		t.Fatal("changing only PlayStore.enabled hid the original Play instance")
	}
	conflict(stock, "tag.id", "default")
	stock.Config.Set("PlayStore.enabled", "yes")
	// Missing originals must block a launch before any emulation or ADB work.
	blocked := func(in *avd.Instance, name string) {
		t.Helper()
		_, err := m.prepareLaunch(t.Context(), in, instsettings.Settings{}, false)
		if errs.CodeOf(err) != errs.NotReady || !strings.Contains(err.Error(), name) {
			t.Fatalf("expected the missing instance image %s, got %v", name, err)
		}
	}
	playParent := filepath.Dir(stockDir)
	if err := os.Rename(playParent, playParent+".backup"); err != nil {
		t.Fatal(err)
	}
	blocked(stock, root.NextSystemImageName)
	if err := os.Rename(playParent+".backup", playParent); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "build.prop")); err != nil {
		t.Fatal(err)
	}
	blocked(d, root.DigitalisImageName)
}

func TestDigitalisPreviewRejectsOldDisks(t *testing.T) {
	manager, _ := digitalisTestRoot(t)
	index := 1
	if _, err := manager.Create(t.Context(), CreateRequest{Index: &index, filesOnly: true}); err != nil {
		t.Fatal(err)
	}
	instance, err := manager.instance(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireBootableEngine(instance); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{userdataBacking, userdataOverlay} {
		path := filepath.Join(instance.Dir, name)
		if err := os.WriteFile(path, []byte("legacy"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := requireBootableEngine(instance); errs.CodeOf(err) != errs.Unsupported {
			t.Fatalf("expected Preview to reject %s, got %v", name, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDigitalisInvalidProductDoesNotCreateAVD(t *testing.T) {
	m, dir := digitalisTestRoot(t)
	if err := os.Remove(filepath.Join(dir, "vendor.img")); err != nil {
		t.Fatal(err)
	}
	i := 1
	if _, err := m.Create(t.Context(), CreateRequest{Index: &i}); errs.CodeOf(err) != errs.NotReady ||
		!strings.Contains(err.Error(), root.DigitalisImageName) {
		t.Fatalf("missing product: %v", err)
	}
	for _, path := range []string{avd.Dir(m.Root, i), avd.IniPath(m.Root, i)} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected AVD at %s: %v", path, err)
		}
	}
}

func TestDigitalisDoesNotAliasPlay(t *testing.T) {
	m, dir := digitalisTestRoot(t)
	r := m.Root
	stock := filepath.Join(r.RuntimeSDK(), root.NextSystemImageTarget())
	parent := filepath.Dir(stock)
	for _, link := range []string{parent, stock} {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(link+".absent", link); err != nil {
			t.Fatal(err)
		}
		if r.UseDigitalis() || r.ImageChoice(true).Satisfied() || !r.DigitalisInstalled() {
			t.Fatalf("broken Play link %s changed the product or blocked an existing Digitalis image", link)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	noSharedImage := func() {
		t.Helper()
		if r.UseDigitalis() || r.DigitalisInstalled() || r.LinuxPlayImageInstalled() ||
			r.ImageChoice(true).Satisfied() || components.BuiltInPlayStore(r).Ready {
			t.Fatal("shared system.img accepted as an installed product")
		}
		for _, path := range []string{root.DigitalisImageDir, root.NextSystemImageTarget()} {
			for _, c := range r.SDKComponentsForImage(path) {
				if c.ID == "system-image" && c.Installed {
					t.Fatalf("shared image reported as installed for %s", path)
				}
			}
		}
		check, err := m.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var advice string
		for _, item := range check.Items {
			if item.ID == "components" {
				advice = item.Advice
			}
		}
		if !strings.Contains(advice, "system.img") || strings.Contains(advice, "modavd.exe") {
			t.Fatalf("expected Linux advice for shared images, got %q", advice)
		}
		i := 1
		if _, err := m.Create(t.Context(), CreateRequest{Index: &i}); errs.CodeOf(err) != errs.NotReady ||
			!strings.Contains(err.Error(), "system.img") {
			t.Fatalf("expected a shared partition error, got %v", err)
		}
	}
	if err := os.Symlink(dir, stock); err != nil {
		t.Fatal(err)
	}
	noSharedImage()
	if err := os.Remove(stock); err != nil {
		t.Fatal(err)
	}
	putImageFiles(t, stock)
	if !r.LinuxPlayImageInstalled() || !r.DigitalisInstalled() {
		t.Fatal("distinct files with identical contents must remain usable")
	}
	system := filepath.Join(dir, "system.img")
	if err := os.Remove(system); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(stock, "system.img"), system); err != nil {
		t.Fatal(err)
	}
	noSharedImage()
}
