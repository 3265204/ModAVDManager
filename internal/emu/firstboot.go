package emu

import (
	"context"
	"modavd/internal/emu/guesthome"

	"modavd/internal/engine"
	"modavd/internal/jsonord"
	"modavd/internal/root"
)

// firstBootInit is the persistent setup after the first boot (AUTO-MAS _first_boot_init), recorded in mas-avd.json:
// Bluetooth off, no immersive-mode hint, phone apps disabled, the light launcher, the renderer. A failed item leaves
// initialized=false and the next boot tries again.
func (m *Manager) firstBootInit(ctx context.Context, i int) {
	m.Log.Infof("ModAVD 实例 %d 首次开机，正在初始化", i)
	var failures []string

	// Wi-Fi is not turned off here: every boot turns it on with the fastpath (setupNetwork)
	if res := m.shell(ctx, i, "svc bluetooth disable ; settings put secure immersive_mode_confirmations confirmed", 0); res.Code != 0 {
		failures = append(failures, "基础设置: "+res.Out)
	}
	if err := m.guestTune().DisableClassicPreinstalled(ctx, i); err != "" {
		failures = append(failures, err)
	}

	launcher := m.guestHome().Install(ctx, i, engine.Classic, true)

	// The classic engine never reads config.ini's hw.gpu.mode (only the new one does), so the detection is recorded
	// without a render setting: "" keeps the record as it was.
	renderer, software, _ := m.guestTune().RendererState(ctx, i, "")
	if ctx.Err() != nil {
		// the commands above were cut short: do not record a half run, the next boot does it again
		return
	}

	if err := m.writeInitMeta(i, len(failures) == 0, launcher, renderer, software, "", failures); err != nil {
		m.Log.Warnf("ModAVD 实例 %d 初始化结果没写进 mas-avd.json，下次开机重做: %v", i, err)
	}
	if len(failures) > 0 {
		m.Log.Warnf("ModAVD 实例 %d 初始化有失败项，下次开机重试: %s", i, pyList(failures))
	} else {
		m.Log.Infof("ModAVD 实例 %d 初始化完成（桌面: %s）", i, launcher)
	}
}

// writeInitMeta merges the first-boot result into instances.<i> like AUTO-MAS update_instance_meta: existing keys
// keep their place, new ones are appended in its keyword order. gpuMode is the render setting (config.ini
// hw.gpu.mode) the renderer detection was made with, recorded next to it so a later boot can tell whether it has to
// read the renderer again (ModAVD/ModAVD#612); "" records no such key (the classic engine has no render setting).
// A renderer read that gave nothing (renderer "") records nothing about the renderer: an empty reading is not a
// detection, and overwriting a good record with it would make the next boot skip its retry.
func (m *Manager) writeInitMeta(i int, ok bool, launcher, renderer string, software bool, gpuMode string, failures []string) error {
	return m.Root.EditInstanceMeta(i, func(meta *jsonord.Obj) error {
		errsList := make([]*jsonord.Value, len(failures))
		for k, f := range failures {
			errsList[k] = jsonord.NewString(f)
		}
		meta.Set("initialized", jsonord.NewBool(ok))
		meta.Set("initializedAt", jsonord.NewString(root.NowISO()))
		meta.Set("launcher", jsonord.NewString(launcher))
		if renderer != "" {
			meta.Set("renderer", jsonord.NewString(renderer))
			meta.Set("softwareRenderer", jsonord.NewBool(software))
			if gpuMode != "" {
				meta.Set("gpuMode", jsonord.NewString(gpuMode))
			}
		}
		meta.Set("initErrors", jsonord.NewArray(errsList...))
		if launcher == guesthome.Package {
			meta.Set("launcherVersionCode", jsonord.NewInt(root.LauncherVersionCode))
		}
		return nil
	})
}

// The Manager pins guest operations to the same instance as the current boot.
func (m *Manager) guestHome() guesthome.Service {
	return guesthome.Service{Root: m.Root, Log: m.Log, Su: m.su, GuestAt: func(ctx context.Context, i int) guesthome.IO {
		g := m.guestIO(ctx, i)
		return guesthome.IO{Shell: g.shell, ADB: g.adb}
	}}
}
