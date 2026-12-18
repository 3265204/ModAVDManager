package emu

import (
	"context"

	emuregional "modavd/internal/emu/regional"
	"modavd/internal/jsonord"
	"modavd/internal/regional"
)

// Thin facade forwarding regional settings APIs to internal/emu/regional.
const KeepGuestTimeZoneEnv = emuregional.KeepGuestTimeZoneEnv

type (
	RegionalConfig = emuregional.Config
	RegionalGuest  = emuregional.Guest
	RegionalResult = emuregional.Result
)

func regionalConfig(meta *jsonord.Obj) *RegionalConfig { return emuregional.ConfigOf(meta) }

func propertyValue(v string) string { return emuregional.PropertyValue(v) }

func parseGuestRegional(out string) (*RegionalGuest, string) { return emuregional.ParseGuest(out) }

func (m *Manager) regionalService() *emuregional.Service {
	return &emuregional.Service{
		Root:           m.Root,
		Log:            m.Log,
		RequireWindows: requireWindows,
		HostLanguage:   m.hostLanguage,
		HostTimeZone:   m.hostTimeZone,
		CheckInstance: func(i int) error {
			_, err := m.instance(i)
			return err
		},
		ReadLiveInfo: func(ctx context.Context, i int) (emuregional.LiveInfo, error) {
			in, err := m.Info(ctx, i)
			if err != nil {
				return emuregional.LiveInfo{}, err
			}
			return emuregional.LiveInfo{Config: in.Regional, Booted: in.Booted, Busy: in.Busy}, nil
		},
		WriteFileReplace: writeFileReplace,
		Push:             m.push,
		Shell:            m.shell,
		Su:               m.su,
	}
}

func (m *Manager) readRegional(i int) (*regional.Settings, error) {
	return m.regionalService().ReadSettings(i)
}

func (m *Manager) regionalChoices(language, zone *string) (l, z *string, request *regional.LocaleRequest, err error) {
	return m.regionalService().Choices(language, zone)
}

func (m *Manager) newRegional(language, zone *string) (*regional.Settings, error) {
	return m.regionalService().NewSettings(language, zone)
}

func (m *Manager) saveRegional(i int, language, zone *string, request *regional.LocaleRequest) error {
	return m.regionalService().Save(i, language, zone, request)
}

func (m *Manager) localeBootPath(i int) string {
	return m.regionalService().LocaleBootPath(i)
}

func (m *Manager) zoneBootPath(i int) string {
	return m.regionalService().ZoneBootPath(i)
}

func (m *Manager) regionalLaunch(i int) (args, env []string, err error) {
	return m.regionalService().Launch(i)
}

func (m *Manager) applyZoneOnce(i int, mode bootSetup) error {
	return m.regionalService().ApplyZoneOnce(i, mode == setupAdopted)
}

func (m *Manager) regionalCommand(ctx context.Context, i int, request *regional.LocaleRequest) (map[string]string, error) {
	return m.regionalService().RunCommand(ctx, i, request)
}

func (m *Manager) applyRegional(ctx context.Context, i int, mode bootSetup) error {
	return m.regionalService().Apply(ctx, i, mode == setupAdopted)
}

func (m *Manager) Regional(ctx context.Context, i int) (*RegionalResult, error) {
	return m.regionalService().Read(ctx, i)
}
