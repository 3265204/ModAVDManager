package avd

import "modavd/internal/instsettings"

// A custom size is emulator.resolution in the instance's modavd.toml, and config.ini, which the emulator reads, gets
// it from there: with every change and before every boot. The presets stay in config.ini alone, with the setting at
// auto, as before custom sizes existed.

// pinnedSize is the size modavd.toml of the instance folder dir sets; nil: config.ini decides.
func pinnedSize(dir string) *DisplaySize {
	s, _ := instsettings.Load(dir, nil)
	w, h, ok := instsettings.ParseResolution(s.Resolution)
	if !ok {
		return nil
	}
	return &DisplaySize{w, h}
}

// ResolutionSetting is what a change to a preset or a size writes as emulator.resolution of the instance folder dir.
// write is false when the file already leaves the resolution to config.ini and still should.
func ResolutionSetting(dir string, preset *int, size *DisplaySize) (value string, write bool) {
	if preset == nil && size == nil {
		return "", false
	}
	if size != nil && size.Preset() == 0 {
		return size.String(), true
	}
	s, _ := instsettings.Load(dir, nil)
	return instsettings.AutoValue, s.Source(instsettings.KeyResolution) == instsettings.File || s.Invalid(instsettings.KeyResolution)
}

// SaveNewSize writes the custom size of a new instance, whose folder is there and not listed yet.
func SaveNewSize(dir string, opt CreateOptions) error {
	if opt.Size == nil || opt.Size.Preset() != 0 {
		return nil
	}
	return instsettings.Save(dir, opt.Engine, [][2]string{{instsettings.KeyResolution, opt.Size.String()}})
}

// showPinnedSize puts the size modavd.toml sets into the config.ini values in memory, so that an edit of the file
// shows before the boot that applies it.
func showPinnedSize(cfg *Ini, dir string) {
	if cfg.Len() == 0 {
		return
	}
	if size := pinnedSize(dir); size != nil {
		for _, kv := range displayChanges(cfg, size.Preset(), "", 0, size)[:2] { // width and height
			cfg.Set(kv[0], kv[1])
		}
	}
}
