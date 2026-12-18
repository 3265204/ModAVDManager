package emu

import (
	"context"

	"modavd/internal/appproxy"
	"modavd/internal/avd"
	emuappproxy "modavd/internal/emu/appproxy"
	"modavd/internal/engine"
	"modavd/internal/jsonord"
)

// Thin facade forwarding per-app proxy APIs to internal/emu/appproxy.
const proxyExe = emuappproxy.ProxyExe

type (
	AppProxyResult     = emuappproxy.Result
	AppProxySummary    = emuappproxy.Summary
	AppProxyTestResult = emuappproxy.TestResult
	AppProxyProbe      = emuappproxy.Probe
	AppProxySuggestion = emuappproxy.Suggestion
	carried            = emuappproxy.Carried
)

var (
	daemonFile     = emuappproxy.DefaultDaemonFile
	errOtherDaemon = emuappproxy.ErrOtherDaemon
)

func settingOf(meta *jsonord.Obj) (appproxy.Setting, error) { return emuappproxy.SettingOf(meta) }

func settingValue(old *jsonord.Value, s appproxy.Setting) *jsonord.Value {
	return emuappproxy.SettingValue(old, s)
}

func appProxySummary(meta *jsonord.Obj) *AppProxySummary { return emuappproxy.SummaryOf(meta) }

func nextProxyPending(s appproxy.Setting, g *appproxy.Status) bool {
	return emuappproxy.NextProxyPending(s, g)
}

func proxyABI(inst *avd.Instance) string { return emuappproxy.ProxyABI(inst) }

func sumOf(out string) string { return emuappproxy.SumOf(out) }

func ProbeAppProxy(ctx context.Context, server string, withUDP bool) (*AppProxyProbe, error) {
	return emuappproxy.ProbeAppProxy(ctx, server, withUDP)
}

func SuggestAppProxy(ctx context.Context) (*AppProxySuggestion, error) {
	return emuappproxy.SuggestAppProxy(ctx)
}

func (m *Manager) appProxyService() *emuappproxy.Service {
	return &emuappproxy.Service{
		Root:                 m.Root,
		Log:                  m.Log,
		RequireLifecycle:     requireLifecycle,
		Instance:             m.instance,
		StrictEngineAt:       func(i int, action string) (engine.Spec, error) { return strictEngineAt(m, i, action) },
		StrictEngineMeta:     strictEngineMeta,
		RequireEngineFeature: requireEngineFeature,
		RequireNextServices:  requireNextServices,
		NotCreated:           m.creationAttempt().RequireReady,
		QemuOf:               m.qemuOf,
		BootCompleted:        m.bootCompleted,
		Lock:                 m.lock,
		Push:                 m.push,
		Shell:                m.shell,
		Su:                   m.su,
		DaemonFile:           func(abi string) (carried, error) { return daemonFile(abi) },
		NextProxyExe:         nextModuleDir + "/" + nextProxyFile,
	}
}

func (m *Manager) AppProxy(ctx context.Context, i int) (*AppProxyResult, error) {
	return m.appProxyService().Get(ctx, i)
}

func (m *Manager) SetAppProxy(ctx context.Context, i int, c appproxy.Change) (*AppProxyResult, error) {
	return m.appProxyService().Set(ctx, i, c)
}

func (m *Manager) TestAppProxy(ctx context.Context, i int) (*AppProxyTestResult, error) {
	return m.appProxyService().Test(ctx, i)
}

func (m *Manager) applyAppProxy(ctx context.Context, i int) (appproxy.Setting, *appproxy.Status, error) {
	return m.appProxyService().Apply(ctx, i)
}

func (m *Manager) guestStatus(ctx context.Context, i int, notes *[]string) (*appproxy.Status, string) {
	return m.appProxyService().GuestStatus(ctx, i, notes)
}

func (m *Manager) setupAppProxy(ctx context.Context, i int) {
	m.appProxyService().Setup(ctx, i)
}
