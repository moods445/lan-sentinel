package release

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSignVerify(t *testing.T) {
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"version":"0.6.0","files":{"linux-amd64":{"name":"sentinel-agent-linux-amd64","sha256":"` + strings.Repeat("a", 64) + `","size":123}}}`)
	sig, err := Sign(raw, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(raw, sig, pub); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := Verify([]byte(strings.Replace(string(raw), "0.6.0", "0.6.1", 1)), sig, pub); err != ErrSignature {
		t.Fatalf("tampered manifest accepted: %v", err)
	}
	otherPriv, otherPub, _ := GenerateKey()
	_ = otherPriv
	if err := Verify(raw, sig, otherPub); err != ErrSignature {
		t.Fatalf("wrong key accepted: %v", err)
	}
}

func TestParseAndLookup(t *testing.T) {
	m := Manifest{Version: "v0.6.0", Files: map[string]File{
		"linux-amd64": {Name: "sentinel-agent-linux-amd64", SHA256: strings.Repeat("b", 64), Size: 10},
		"linux-armv7": {Name: "sentinel-agent-linux-armv7", SHA256: strings.Repeat("c", 64), Size: 10},
	}}
	raw, _ := json.Marshal(m)
	got, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "0.6.0" {
		t.Fatalf("version = %q", got.Version)
	}
	f, err := got.Lookup("linux", "arm")
	if err != nil || f.Name != "sentinel-agent-linux-armv7" {
		t.Fatalf("arm lookup = %v, %v", f, err)
	}
	if _, err := got.Lookup("windows", "amd64"); err == nil {
		t.Fatal("expected missing artifact error")
	}
}

func TestParseRejectsBadPaths(t *testing.T) {
	bad := []string{
		`{"version":"0.6.0","files":{"linux-amd64":{"name":"../../etc/passwd","sha256":"` + strings.Repeat("a", 64) + `","size":1}}}`,
		`{"version":"../x","files":{}}`,
		`{"version":"0.6.0","files":{}}`,
	}
	for _, s := range bad {
		if _, err := Parse([]byte(s)); err == nil {
			t.Fatalf("accepted invalid manifest: %s", s)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.6.0", "0.5.2", 1},
		{"v0.6.0", "0.6.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"1.0.0-rc1", "1.0.0", 0},
		{"0.4.0", "0.4.1", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Fatalf("CompareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}
