package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func v2Fixture(t *testing.T) (channelManifest, []byte, []byte) {
	p, blob, _ := makeRelease(t, map[string]string{"rpg-client.jar": "rpg", "fabric-api.jar": "api"})
	p.ID = packID(p)
	p.AllowedMods = []string{"rpg_client", "fabric-api"}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	must(t, z.Close())
	return channelManifest{2, 1, launcherBlob{"0.2.0", digest([]byte("exe"))}, p, branding{Name: "Test RPG", ServerAddress: "example.test:25565", BackgroundColor: "#171b22", TextColor: "#eee9de", AccentColor: "#d8b46a", ArchiveSha256: digest(b.Bytes()), Files: map[string]string{}}}, blob, b.Bytes()
}
func signFixture(t *testing.T, m channelManifest, key ed25519.PrivateKey) []byte {
	raw, e := json.Marshal(m)
	must(t, e)
	out, e := json.Marshal(signedManifest{base64.StdEncoding.EncodeToString(raw), base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))})
	must(t, e)
	return out
}
func TestSignedChannelAndRollback(t *testing.T) {
	m, _, _ := v2Fixture(t)
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	signed := signFixture(t, m, key)
	if _, e = verifyChannel(signed, pub); e != nil {
		t.Fatal(e)
	}
	other, _, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	if _, e = verifyChannel(signed, other); e == nil {
		t.Fatal("wrong key accepted")
	}
	bad := append([]byte(nil), signed...)
	bad[len(bad)/2] ^= 1
	if _, e = verifyChannel(bad, pub); e == nil {
		t.Fatal("tamper accepted")
	}
	previous := publicKeyText
	publicKeyText = base64.StdEncoding.EncodeToString(pub)
	defer func() { publicKeyText = previous }()
	root, dir := t.TempDir(), t.TempDir()
	must(t, replace(filepath.Join(dir, "launcher-config.json"), []byte(`{"localChannel":true}`)))
	path := filepath.Join(dir, "kanal", "latest.json")
	must(t, replace(path, signed))
	_, _, e = loadChannel(root, dir)
	must(t, e)
	m.Sequence = 2
	must(t, replace(path, signFixture(t, m, key)))
	_, _, e = loadChannel(root, dir)
	must(t, e)
	m.Sequence = 1
	must(t, replace(path, signFixture(t, m, key)))
	if _, _, e = loadChannel(root, dir); e == nil {
		t.Fatal("rollback accepted")
	}
	m.Sequence = 2
	m.Branding.Name = "Changed"
	must(t, replace(path, signFixture(t, m, key)))
	if _, _, e = loadChannel(root, dir); e == nil {
		t.Fatal("same sequence changed")
	}
}
func TestManagedMigrationAndQuarantine(t *testing.T) {
	m, blob, images := v2Fixture(t)
	root := t.TempDir()
	dir, e := installBrand(root, m.Branding, images)
	must(t, e)
	instance, e := prepareManaged(root, m, blob, dir)
	must(t, e)
	must(t, markActive(root, m.Pack))
	options := filepath.Join(instance, "minecraft", "options.txt")
	must(t, replace(options, []byte("settings")))
	rogue := filepath.Join(instance, "minecraft", "mods", "freecam.jar")
	must(t, replace(rogue, []byte("rogue")))
	if _, e = prepareManaged(root, m, blob, dir); e == nil {
		t.Fatal("extra mod accepted")
	}
	if verifyManaged(instance) == nil {
		t.Fatal("wrapper accepted extra")
	}
	must(t, quarantineExtras(root, instance, m.Pack.Files))
	must(t, verifyManaged(instance))
	files, _ := filepath.Glob(filepath.Join(root, "odlozone-mody", "*", "freecam.jar"))
	if len(files) != 1 {
		t.Fatal("missing backup")
	}
	p, next, _ := makeRelease(t, map[string]string{"rpg-client.jar": "updated", "fabric-api.jar": "api"})
	p.ID = packID(p)
	p.AllowedMods = m.Pack.AllowedMods
	m.Pack = p
	second, e := prepareManaged(root, m, next, dir)
	must(t, e)
	b, e := os.ReadFile(filepath.Join(second, "minecraft", "options.txt"))
	must(t, e)
	if string(b) != "settings" {
		t.Fatal("lost same-version settings")
	}
	m.Pack.Game = "26.1.2"
	m.Pack.ID = packID(m.Pack)
	third, e := prepareManaged(root, m, next, dir)
	must(t, e)
	if _, e = os.Stat(filepath.Join(third, "minecraft", "options.txt")); !os.IsNotExist(e) {
		t.Fatal("copied incompatible settings")
	}
	if _, e = os.Stat(options); e != nil {
		t.Fatal("removed old settings")
	}
	m.Branding.Name = "New name"
	before := m.Pack.ID
	again, e := prepareManaged(root, m, next, dir)
	must(t, e)
	if again != third || before != m.Pack.ID {
		t.Fatal("branding changed pack identity")
	}
	must(t, replace(filepath.Join(third, "minecraft", "mods", "rpg-client.jar"), []byte("tampered")))
	if verifyManaged(third) == nil {
		t.Fatal("tamper accepted")
	}
	_, e = prepareManaged(root, m, next, dir)
	must(t, e)
	must(t, verifyManaged(third))
}
func TestV2HTTPSChannelAndCorruptDownload(t *testing.T) {
	m, blob, _ := v2Fixture(t)
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	previousKey, previousHTTP := publicKeyText, httpClient
	publicKeyText = base64.StdEncoding.EncodeToString(pub)
	defer func() { publicKeyText = previousKey; httpClient = previousHTTP }()
	body := blob
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest.json":
			w.Write(signFixture(t, m, key))
		case "/releases/" + m.Pack.ArchiveSha256 + ".zip":
			requests++
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	httpClient = server.Client()
	root, dir := t.TempDir(), t.TempDir()
	cfg, _ := json.Marshal(map[string]string{"updateUrl": server.URL + "/releases/latest.json"})
	must(t, replace(filepath.Join(dir, "launcher-config.json"), cfg))
	got, source, e := loadChannel(root, dir)
	must(t, e)
	if got.Pack.ID != m.Pack.ID || source.embedded {
		t.Fatal("unexpected release")
	}
	data, e := source.blob(root, m.Pack.ArchiveSha256, ".zip", packLimit, nil)
	must(t, e)
	if !bytes.Equal(data, blob) {
		t.Fatal("wrong archive")
	}
	_, e = source.blob(root, m.Pack.ArchiveSha256, ".zip", packLimit, nil)
	must(t, e)
	if requests != 1 {
		t.Fatal("verified cache unused")
	}
	body = []byte("corrupt")
	must(t, replace(filepath.Join(root, "cache", m.Pack.ArchiveSha256+".zip"), body))
	if _, e = source.blob(root, m.Pack.ArchiveSha256, ".zip", packLimit, nil); e == nil {
		t.Fatal("corrupt cache and download accepted")
	}
	server.Close()
	if _, _, e = loadChannel(root, dir); e == nil {
		t.Fatal("offline channel silently accepted")
	}
	must(t, replace(filepath.Join(dir, "launcher-config.json"), []byte(`{"updateUrl":"http://example.test/latest.json"}`)))
	if _, _, e = loadChannel(root, dir); e == nil {
		t.Fatal("insecure HTTP accepted")
	}
}

func TestSingleExecutableUsesHTTPSWithoutSidecars(t *testing.T) {
	if defaultUpdateURL != "https://updates.cobblethrone.com/latest.json" {
		t.Fatal("official HTTPS default missing")
	}
	m, pack, images := v2Fixture(t)
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	previousKey, previousHTTP, previousURL := publicKeyText, httpClient, defaultUpdateURL
	t.Cleanup(func() { publicKeyText, httpClient, defaultUpdateURL = previousKey, previousHTTP, previousURL })
	publicKeyText = base64.StdEncoding.EncodeToString(pub)
	signed := signFixture(t, m, key)
	manifestRequests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			manifestRequests++
			w.Write(signed)
		case "/" + m.Pack.ArchiveSha256 + ".zip":
			w.Write(pack)
		case "/" + m.Branding.ArchiveSha256 + ".zip":
			w.Write(images)
		case "/" + m.Launcher.SHA256 + ".exe":
			w.Write([]byte("exe"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	httpClient, defaultUpdateURL = server.Client(), server.URL+"/latest.json"
	for _, config := range []string{"absent", `{}`, `{"updateUrl":""}`} {
		t.Run(config, func(t *testing.T) {
			root, dir := t.TempDir(), t.TempDir()
			if config != "absent" {
				must(t, replace(filepath.Join(dir, "launcher-config.json"), []byte(config)))
				// An old local folder must not silently take precedence over the live channel.
				must(t, replace(filepath.Join(dir, "kanal", "latest.json"), []byte("old local manifest")))
			}
			before := manifestRequests
			got, source, err := loadChannel(root, dir)
			must(t, err)
			if manifestRequests != before+1 || source.embedded || source.endpoint == nil || source.endpoint.String() != defaultUpdateURL || got.Pack.ID != m.Pack.ID {
				t.Fatal("standalone EXE did not use the signed HTTPS channel")
			}
			for _, artifact := range []struct {
				hash, extension string
				data            []byte
			}{{m.Pack.ArchiveSha256, ".zip", pack}, {m.Branding.ArchiveSha256, ".zip", images}, {m.Launcher.SHA256, ".exe", []byte("exe")}} {
				data, err := source.blob(root, artifact.hash, artifact.extension, packLimit, nil)
				must(t, err)
				if !bytes.Equal(data, artifact.data) {
					t.Fatal("wrong standalone update artifact")
				}
			}
			if config == "absent" {
				entries, err := os.ReadDir(dir)
				must(t, err)
				if len(entries) != 0 {
					t.Fatal("created a required file next to the executable")
				}
			}
		})
	}
	signed = []byte(`{"payload":"invalid","signature":"invalid"}`)
	if _, _, err := loadChannel(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("standalone EXE accepted an invalid signature or used embedded fallback")
	}
	server.Close()
	if _, _, err := loadChannel(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("standalone EXE silently used an old pack when HTTPS was unavailable")
	}
}

func TestLocalChannelRequiresExplicitOptIn(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "launcher-config.json")
	must(t, replace(config, []byte(`{"localChannel":true}`)))
	_, source, e := loadChannel(t.TempDir(), dir)
	if e == nil || source.embedded || source.endpoint != nil {
		t.Fatal("public build must require a complete local channel rather than an embedded mod pack")
	}
	must(t, replace(config, []byte(`{"localChannel":true,"updateUrl":"https://example.test/latest.json"}`)))
	if _, _, e = loadChannel(t.TempDir(), dir); e == nil {
		t.Fatal("ambiguous local and HTTPS configuration accepted")
	}
}

func TestPublicBootstrapAndLicenses(t *testing.T) {
	if len(payload) != 0 {
		t.Fatal("public launcher must not embed private mod binaries")
	}
	must(t, validateEmbedded())
	for _, notice := range []string{"MIT License", "Copyright 2009 The Go Authors", "rsrc Authors", "Prism Launcher"} {
		if !strings.Contains(string(licenseNotices), notice) {
			t.Fatal("missing embedded license notice: " + notice)
		}
	}
}
func TestArchiveTraversalAndFailedSwap(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.Create("../outside")
	must(t, e)
	w.Write([]byte("bad"))
	must(t, z.Close())
	if _, e = unpackVerified(b.Bytes(), digest(b.Bytes()), map[string]string{"../outside": digest([]byte("bad"))}, 100); e == nil {
		t.Fatal("traversal")
	}
	dir := t.TempDir()
	target, staged := filepath.Join(dir, "launcher.exe"), filepath.Join(dir, "launcher.exe.new")
	must(t, replace(target, []byte("old")))
	must(t, replace(staged, []byte("new")))
	if swapLauncher(target, staged, digest([]byte("wrong"))) == nil {
		t.Fatal("unverified update")
	}
	must(t, swapLauncher(target, staged, digest([]byte("new"))))
	must(t, restoreLauncher(target))
	old, e := os.ReadFile(target)
	must(t, e)
	if string(old) != "old" {
		t.Fatal("rollback lost old executable")
	}
}
func TestBridgeAuthorizationAndState(t *testing.T) {
	b, e := newBridge()
	must(t, e)
	defer b.close()
	res, e := http.Post(b.URL+"/event", "application/json", strings.NewReader(`{"type":"starting"}`))
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("unauthenticated IPC")
	}
	if bridgePost(b.URL, b.Token, gameEvent{Type: "switch-account"}) == nil {
		t.Fatal("account switch before game")
	}
	must(t, bridgePost(b.URL, b.Token, gameEvent{Type: "starting"}))
	if bridgePost(b.URL, b.Token, gameEvent{Type: "starting"}) == nil {
		t.Fatal("double launch")
	}
	must(t, bridgePost(b.URL, b.Token, gameEvent{Type: "started", PID: 123}))
	must(t, bridgePost(b.URL, b.Token, gameEvent{Type: "ready", PackID: digest([]byte("pack"))}))
	must(t, bridgePost(b.URL, b.Token, gameEvent{Type: "switch-account"}))
	must(t, bridgePost(b.URL, b.Token, gameEvent{Type: "exited"}))
}
func TestAccountNamesOnly(t *testing.T) {
	root := t.TempDir()
	must(t, replace(filepath.Join(root, "dane-prism", "accounts.json"), []byte(`{"accounts":[{"type":"MSA","profile":{"name":"Player_1"},"msa":{"token":"secret"}},{"type":"Offline","profile":{"name":"Offline"}}]}`)))
	names, e := prismProfiles(root)
	must(t, e)
	if len(names) != 1 || names[0] != "Player_1" {
		t.Fatal(names)
	}
}
