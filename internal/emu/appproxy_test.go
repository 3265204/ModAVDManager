//go:build windows

package emu

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"modavd/internal/appproxy"
	"modavd/internal/appproxy/testproxy"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/jsonord"
)

func startTestProxy(t *testing.T, mode testproxy.Mode) *testproxy.Proxy {
	t.Helper()
	p, err := testproxy.Start(testproxy.Options{Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// deadPort is a loopback port nobody listens on.
func deadPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// noHostProxy clears the proxy variables, so auto finds what the test sets (and the Windows settings, which a test
// cannot fake from here, are only read when none is set).
func noHostProxy(t *testing.T) {
	for _, k := range []string{"ALL_PROXY", "all_proxy", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy",
		"NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
}

func TestAppProxyClearServer(t *testing.T) {
	m, _ := opsTestManager(t)
	ctx := t.Context()
	i := 3
	if _, err := m.Create(ctx, CreateRequest{filesOnly: true, Index: &i}); err != nil {
		t.Fatal(err)
	}
	old, err := jsonord.Parse([]byte(`{"enabled":true,"server":"http://10.0.2.2:7890","apps":["a.b"],"dns":"1.1.1.1:53","extra":"keep"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Root.UpdateInstanceMeta(i, map[string]*jsonord.Value{appproxy.MetaKey: old}); err != nil {
		t.Fatal(err)
	}
	empty, off := "", false
	if _, err := m.SetAppProxy(ctx, i, appproxy.Change{Server: &empty}); errs.CodeOf(err) != errs.InvalidArgument {
		t.Fatalf("clear while enabled: %v", err)
	}
	if r, err := m.AppProxy(ctx, i); err != nil || !r.Enabled || r.Server != "http://10.0.2.2:7890" {
		t.Fatalf("rejected change: %+v %v", r, err)
	}
	for range 2 {
		r, err := m.SetAppProxy(ctx, i, appproxy.Change{Enabled: &off, Server: &empty})
		if err != nil || r.Enabled || r.Server != "" || r.Applied != "off" {
			t.Fatalf("clear: %+v %v", r, err)
		}
		r, err = m.AppProxy(ctx, i)
		if err != nil || r.Enabled || r.Server != "" || !slices.Equal(r.Apps, []string{"a.b"}) || r.DNS != "1.1.1.1:53" {
			t.Fatalf("read back: %+v %v", r, err)
		}
		if v, _ := m.Root.InstanceMeta(i).Get(appproxy.MetaKey).Obj().Get("extra").Str(); v != "keep" {
			t.Fatal("lost unknown setting")
		}
	}
}

func TestAppProxySetting(t *testing.T) {
	m, _ := opsTestManager(t)
	ctx := context.Background()
	i := 3
	_, err := m.Create(ctx, CreateRequest{filesOnly: true, Index: &i})
	opsSkipIfNotImplemented(t, err)
	if err != nil {
		t.Fatal(err)
	}
	ptr := func(b bool) *bool { return &b }
	str := func(s string) *string { return &s }

	// never set
	r, err := m.AppProxy(ctx, i)
	if err != nil || r.Enabled || r.Server != "" || r.Apps == nil || len(r.Apps) != 0 || r.Guest != nil {
		t.Fatalf("unset: %+v %v", r, err)
	}
	if in, _ := m.Info(ctx, i); in.AppProxy != nil {
		t.Fatalf("summary of an unset proxy: %+v", in.AppProxy)
	}

	// on, an address without its kind: probed (a SOCKS5 proxy), loopback stored as the guest's 10.0.2.2
	p := startTestProxy(t, testproxy.ModeSOCKS5)
	port := p.Addr().Port()
	r, err = m.SetAppProxy(ctx, i, appproxy.Change{Enabled: ptr(true), Server: str(fmt.Sprintf("localhost:%d", port)),
		Add: []string{"com.example.game"}})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("socks5://10.0.2.2:%d", port)
	if !r.Enabled || r.Server != want || !slices.Equal(r.Apps, []string{"com.example.game"}) || r.Applied != "next_boot" ||
		len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "10.0.2.2") {
		t.Fatalf("on: %+v", r)
	}
	// stored next to the other keys, in order
	meta := m.Root.InstanceMeta(i)
	if !meta.Has("memoryMb") || !slices.Equal(meta.Get(appproxy.MetaKey).Obj().Keys(), []string{"enabled", "server", "apps"}) {
		t.Fatalf("meta keys %v / %v", meta.Keys(), meta.Get(appproxy.MetaKey).Obj().Keys())
	}
	if in, _ := m.Info(ctx, i); in.AppProxy == nil || !in.AppProxy.Enabled || in.AppProxy.Apps != 1 || in.AppProxy.Server != want {
		t.Fatalf("summary %+v", in.AppProxy)
	}

	// off keeps the address and the list
	r, err = m.SetAppProxy(ctx, i, appproxy.Change{Enabled: ptr(false)})
	if err != nil || r.Enabled || r.Server != want || len(r.Apps) != 1 || r.Applied != "off" {
		t.Fatalf("off: %+v %v", r, err)
	}

	// refused changes leave it as it was
	dead := fmt.Sprintf("127.0.0.1:%d", deadPort(t))
	for name, c := range map[string]struct {
		ch   appproxy.Change
		code string
	}{
		"bad package":       {appproxy.Change{Add: []string{"not a package"}}, errs.InvalidArgument},
		"nobody there":      {appproxy.Change{Server: str(dead)}, errs.ProxyUnavailable},
		"not an address":    {appproxy.Change{Server: str("proxy.lan")}, errs.InvalidArgument},
		"name with a kind":  {appproxy.Change{Server: str("socks5://proxy.lan:1080")}, errs.InvalidArgument},
		"nothing to change": {appproxy.Change{}, errs.Usage},
	} {
		if _, err := m.SetAppProxy(ctx, i, c.ch); errs.CodeOf(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	if r, _ := m.AppProxy(ctx, i); r.Enabled || r.Server != want || len(r.Apps) != 1 {
		t.Fatalf("after refused changes: %+v", r)
	}

	// on with an address that does not answer: stored, with a warning
	r, err = m.SetAppProxy(ctx, i, appproxy.Change{Enabled: ptr(true), Server: str("http://" + dead)})
	if err != nil || r.Server != "http://10.0.2.2:"+strings.Split(dead, ":")[1] ||
		!slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "会断网") }) {
		t.Fatalf("dead proxy: %+v %v", r, err)
	}

	// auto: HTTPS_PROXY names an HTTP proxy, but the port speaks SOCKS5 too (a mixed port): SOCKS5 it is
	noHostProxy(t)
	t.Setenv("HTTPS_PROXY", fmt.Sprintf("http://127.0.0.1:%d", port))
	r, err = m.SetAppProxy(ctx, i, appproxy.Change{Server: str("auto"), Apps: &[]string{"a.b", "c.d"}})
	if err != nil || r.Server != want || !slices.Equal(r.Apps, []string{"a.b", "c.d"}) ||
		!slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "HTTPS_PROXY") }) {
		t.Fatalf("auto: %+v %v", r, err)
	}
	// auto with nothing set on the host: an error, nothing changed
	noHostProxy(t)
	t.Setenv("HTTPS_PROXY", "socks5://proxy.lan:1080") // a name: not usable in the guest, skipped
	if _, err := m.SetAppProxy(ctx, i, appproxy.Change{Server: str("auto")}); err != nil && errs.CodeOf(err) != errs.ProxyUnavailable {
		t.Fatalf("auto, nothing usable: %v", err)
	}

	// test: what speaks there, from the host
	if _, err := m.SetAppProxy(ctx, i, appproxy.Change{Server: str(fmt.Sprintf("socks5://127.0.0.1:%d", port))}); err != nil {
		t.Fatal(err)
	}
	noUDP := startTestProxy(t, testproxy.ModeSOCKS5NoUDP)
	if _, err := m.SetAppProxy(ctx, i, appproxy.Change{Server: str(fmt.Sprintf("socks5://127.0.0.1:%d", noUDP.Addr().Port()))}); err != nil {
		t.Fatal(err)
	}
	tr, err := m.TestAppProxy(ctx, i)
	if err != nil || tr.Kind != "socks5" || tr.UDP != "unsupported" || tr.HostAddr != noUDP.Addr().String() || tr.Guest != nil {
		t.Fatalf("test: %+v %v", tr, err)
	}

	// a value that is not a setting (not an object; an object with an address that is no proxy's) is not overwritten
	bad, err := jsonord.Parse([]byte(`{"enabled": true, "server": "socks5://proxy.lan:1080", "apps": ["a.b"]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []*jsonord.Value{jsonord.NewString("x"), bad} {
		if err := m.Root.UpdateInstanceMeta(i, map[string]*jsonord.Value{appproxy.MetaKey: v}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.AppProxy(ctx, i); errs.CodeOf(err) != errs.MetadataUnreadable {
			t.Fatalf("bad value read: %v", err)
		}
		if _, err := m.SetAppProxy(ctx, i, appproxy.Change{Enabled: ptr(false)}); errs.CodeOf(err) != errs.MetadataUnreadable {
			t.Fatalf("bad value overwritten: %v", err)
		}
		if in, _ := m.Info(ctx, i); in.AppProxy == nil {
			t.Error("a bad value: no summary at all")
		}
	}
}

// startMixedProxy listens on a loopback port that answers both a SOCKS5 greeting and an HTTP CONNECT.
func startMixedProxy(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				if b, err := br.Peek(1); err == nil && b[0] == 5 {
					var g [3]byte
					if _, err := io.ReadFull(br, g[:]); err == nil {
						c.Write([]byte{5, 0})
					}
					return
				}
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// TestAppProxyTestKeepsSavedScheme: a mixed port saved as http stays http when tested, with no scheme mismatch note.
func TestAppProxyTestKeepsSavedScheme(t *testing.T) {
	m, _ := opsTestManager(t)
	ctx := context.Background()
	i := 3
	_, err := m.Create(ctx, CreateRequest{filesOnly: true, Index: &i})
	opsSkipIfNotImplemented(t, err)
	if err != nil {
		t.Fatal(err)
	}
	port := startMixedProxy(t)
	server := fmt.Sprintf("http://127.0.0.1:%d", port)
	r, err := m.SetAppProxy(ctx, i, appproxy.Change{Server: &server})
	if err != nil || r.Server != fmt.Sprintf("http://10.0.2.2:%d", port) {
		t.Fatalf("save: %+v %v", r, err)
	}
	tr, err := m.TestAppProxy(ctx, i)
	if err != nil || tr.Kind != "http" || tr.UDPError != "" {
		t.Fatalf("test: %+v %v", tr, err)
	}
	if strings.Contains(tr.UDPError, "那个端口说的是") {
		t.Fatalf("scheme mismatch note: %q", tr.UDPError)
	}
}

// TestSetAppProxyRefusesUnreadableEngine: the list shows an unreadable
// mas-avd.json as classic, but writing the proxy setting reads the engine
// strictly: it is refused before anything is written.
func TestSetAppProxyRefusesUnreadableEngine(t *testing.T) {
	m, _ := opsTestManager(t)
	i := 3
	if _, err := m.Create(t.Context(), CreateRequest{filesOnly: true, Index: &i}); err != nil {
		t.Fatal(err)
	}
	breakMetadata(t, m)
	on, server := true, "socks5://127.0.0.1:9"
	_, err := m.SetAppProxy(t.Context(), i, appproxy.Change{Enabled: &on, Server: &server})
	if errs.CodeOf(err) != errs.MetadataUnreadable ||
		!strings.Contains(err.Error(), "读不到实例 "+strconv.Itoa(i)+" 的引擎类型") {
		t.Fatalf("set proxy with unreadable metadata: %v", err)
	}
	if got, _ := os.ReadFile(m.Root.MetadataPath()); string(got) != `{"broken": ` {
		t.Errorf("metadata rewritten: %q", got)
	}
}

// TestSetAppProxyRechecksEngineAtWrite: the entry is made to read the instance
// as classic (as the list would after a failed read); the write re-reads the
// engine under the metadata lock, sees a next instance and refuses before
// changing the setting.
func TestSetAppProxyRechecksEngineAtWrite(t *testing.T) {
	m, _ := opsTestManager(t)
	i := nextInstance(t, m)
	before, err := os.ReadFile(m.Root.MetadataPath())
	if err != nil {
		t.Fatal(err)
	}
	saved := readInstanceEngine
	readInstanceEngine = func(*Manager, int, string) (engine.Kind, error) { return engine.Classic, nil }
	t.Cleanup(func() { readInstanceEngine = saved })
	on, server := true, "socks5://127.0.0.1:9"
	_, err = m.SetAppProxy(t.Context(), i, appproxy.Change{Enabled: &on, Server: &server})
	if errs.CodeOf(err) != errs.NotReady || !strings.Contains(err.Error(), "实例引擎已变更") {
		t.Fatalf("proxy written despite the engine: %v", err)
	}
	if after, _ := os.ReadFile(m.Root.MetadataPath()); string(after) != string(before) {
		t.Errorf("metadata changed:\n got %s\nwant %s", after, before)
	}
}
