package guestfix

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"modavd/internal/emu/contract"
	"modavd/internal/guestpatch"
	"modavd/internal/root"
)

// LinkerRecord is the host's note of the copy in the guest: the image linker it was made from and the copy's
// hash. A copy that still matches both is mounted without pulling and patching again.
type LinkerRecord struct {
	OrigSHA256 string `json:"orig_sha256"`
	FixSHA256  string `json:"fix_sha256"`
}

// ReadRecord reads path; ok=false when it is missing or not a complete record.
func ReadRecord(path string) (r LinkerRecord, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return LinkerRecord{}, false
	}
	if json.Unmarshal(b, &r) != nil || !isSHA256Hex(r.OrigSHA256) || !isSHA256Hex(r.FixSHA256) {
		return LinkerRecord{}, false
	}
	return r, true
}

// WriteRecord writes r to path (the next boot's reuse).
func WriteRecord(path string, r LinkerRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// LinkerProbe is LinkerProbeScript's answer.
type LinkerProbe struct {
	Zygote  string // first zygote64 PID, "" when it does not run
	Root    bool   // su 0 gave uid 0
	Nsenter string // path, "" when not installed
	OK      bool   // the script answered at all
}

// ParseProbe reads LinkerProbeScript's tagged lines.
func ParseProbe(out string) LinkerProbe {
	var p LinkerProbe
	for _, line := range contract.OutputLines(out) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "zygote="):
			p.Zygote, _, _ = strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "zygote=")), " ")
			p.OK = true
		case strings.HasPrefix(line, "uid="):
			p.Root = strings.TrimSpace(strings.TrimPrefix(line, "uid=")) == "0"
			p.OK = true
		case strings.HasPrefix(line, "nsenter="):
			p.Nsenter = strings.TrimSpace(strings.TrimPrefix(line, "nsenter="))
			p.OK = true
		}
	}
	return p
}

// ParseState reads LinkerStateScript's two hashes ("" for a missing copy).
func ParseState(out string) (orig, alias string) {
	for _, line := range contract.OutputLines(out) {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "orig="); ok {
			orig = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "alias="); ok {
			alias = strings.TrimSpace(v)
		}
	}
	return orig, alias
}

// PlayAliasCache is the host cache path for the Play namespace alias of orig.
func PlayAliasCache(cache, orig string) string {
	return filepath.Join(filepath.Dir(cache), "next-play", orig, CacheName)
}

// PlayAliasMounted reports whether zygote64's namespace already mounts the alias with hash fix.
func PlayAliasMounted(fx AliasIO, fix string) bool {
	res := fx.Shell(`su 0 sh -c 'set -- $(pidof zygote64); [ -n "$1" ] && sha256sum /proc/$1/root`+ImagePath+`'`, 0)
	fields := strings.Fields(res.Out)
	return res.Code == 0 && len(fields) > 0 && fields[0] == fix
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func regularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func fileSHA256(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return guestpatch.SHA256Hex(b)
}

// writeFileReplace writes path through <path>.<tag>.tmp and a rename over it, retried for up to 3 s while another
// process has the target open (an adb push reading it). The temp file is removed on failure.
func writeFileReplace(path string, data []byte, tag string) error {
	tmp := path + "." + tag + ".tmp"
	err := os.WriteFile(tmp, data, 0o644)
	if err == nil {
		err = root.ReplaceWithRetry(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
