package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func makeRelease(t *testing.T, mods map[string]string) (packInfo, []byte, []byte) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	p := packInfo{Schema: 1, Release: "test", Game: "26.3", Loader: "0.20.1", Files: map[string]string{}}
	for name, v := range mods {
		w, e := z.Create(name)
		must(t, e)
		_, e = w.Write([]byte(v))
		must(t, e)
		p.Files[name] = digest([]byte(v))
	}
	must(t, z.Close())
	p.ArchiveSha256 = digest(b.Bytes())
	m, e := json.Marshal(p)
	must(t, e)
	return p, b.Bytes(), m
}

func TestPackTransitions(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	_, fixture, manifest := makeRelease(t, map[string]string{"rpg-client.jar": "rpg", "fabric-api.jar": "api"})
	var initial packInfo
	must(t, json.Unmarshal(manifest, &initial))
	must(t, replace(filepath.Join(dir, "kanal", "latest.json"), manifest))
	must(t, replace(filepath.Join(dir, "kanal", initial.ArchiveSha256+".zip"), fixture))
	p, data, e := loadRelease(root, dir)
	must(t, e)
	must(t, applyPack(root, p, data, nil))
	instance := instancePath(root)
	game := filepath.Join(instance, "minecraft")
	path := filepath.Join(game, "mods", "rpg-client.jar")
	must(t, os.WriteFile(path, []byte("corrupt"), 0600))
	must(t, applyPack(root, p, data, nil))
	ok, e := matches(path, p.Files["rpg-client.jar"])
	must(t, e)
	if !ok {
		t.Fatal("repair failed")
	}
	settings := filepath.Join(game, "options.txt")
	must(t, os.WriteFile(settings, []byte("player settings"), 0600))
	next, archive, _ := makeRelease(t, map[string]string{"rpg-client.jar": "new", "fabric-api.jar": "api", "extra.jar": "extra"})
	unrelated := filepath.Join(game, "mods", "personal.jar")
	must(t, os.WriteFile(unrelated, []byte("personal"), 0600))
	next.Game = "26.4"
	if applyPack(root, next, archive, func() error { return os.ErrPermission }) == nil {
		t.Fatal("changed active instance")
	}
	ok, e = matches(path, p.Files["rpg-client.jar"])
	must(t, e)
	if !ok {
		t.Fatal("partial update while locked")
	}
	must(t, applyPack(root, next, archive, nil))
	config, e := os.ReadFile(filepath.Join(instance, "mmc-pack.json"))
	must(t, e)
	var c components
	must(t, json.Unmarshal(config, &c))
	if c.Items[0].Version != "26.4" {
		t.Fatal(c)
	}
	if applyPack(root, next, payload, nil) == nil {
		t.Fatal("bad archive accepted")
	}
	must(t, applyPack(root, p, data, nil))
	if _, e = os.Stat(filepath.Join(game, "mods", "extra.jar")); !os.IsNotExist(e) {
		t.Fatal("retired mod remains")
	}
	for file, want := range map[string]string{settings: "player settings", unrelated: "personal"} {
		got, e := os.ReadFile(file)
		must(t, e)
		if string(got) != want {
			t.Fatal(file)
		}
	}
	want := []string{"--dir", filepath.Join(root, "dane-prism"), "--launch", "Any-Try-RPG", "--server", "cobblethrone.com:25565"}
	if !reflect.DeepEqual(prismArgs(root, true), want) || !reflect.DeepEqual(prismArgs(root, false), want[:2]) {
		t.Fatal("CLI arguments")
	}
}

func TestHttpsAndLocalChannels(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	next, blob, manifest := makeRelease(t, map[string]string{"rpg-client.jar": "release2", "fabric-api.jar": "api"})
	transfers := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/pack/latest.json", func(w http.ResponseWriter, r *http.Request) { w.Write(manifest) })
	mux.HandleFunc("/pack/"+next.ArchiveSha256+".zip", func(w http.ResponseWriter, r *http.Request) { transfers++; w.Write(blob) })
	s := httptest.NewTLSServer(mux)
	defer s.Close()
	old := httpClient
	httpClient = s.Client()
	defer func() { httpClient = old }()
	config := filepath.Join(dir, "launcher-config.json")
	cfg, _ := json.Marshal(map[string]string{"updateUrl": s.URL + "/pack/latest.json"})
	must(t, replace(config, cfg))
	for range 2 {
		p, b, e := loadRelease(root, dir)
		must(t, e)
		must(t, applyPack(root, p, b, nil))
	}
	if transfers != 1 {
		t.Fatalf("%d downloads", transfers)
	}
	must(t, os.Remove(config))
	must(t, replace(filepath.Join(dir, "kanal", "latest.json"), manifest))
	must(t, replace(filepath.Join(dir, "kanal", next.ArchiveSha256+".zip"), blob))
	fresh := t.TempDir()
	p, b, e := loadRelease(fresh, dir)
	must(t, e)
	must(t, applyPack(fresh, p, b, nil))
	must(t, replace(filepath.Join(dir, "kanal", next.ArchiveSha256+".zip"), []byte("wrong")))
	if _, _, e := loadRelease(t.TempDir(), dir); e == nil {
		t.Fatal("accepted bad update")
	}
}

func TestOfficialPortable(t *testing.T) {
	archive := os.Getenv("ANYTRY_TEST_PRISM_ZIP")
	if archive == "" {
		t.Skip("official archive not supplied")
	}
	b, e := os.ReadFile(archive)
	must(t, e)
	root := t.TempDir()
	exe, e := installPrism(root, b)
	must(t, e)
	for _, name := range []string{exe, filepath.Join(filepath.Dir(exe), "portable.txt")} {
		_, e = os.Stat(name)
		must(t, e)
	}
	must(t, os.WriteFile(exe, []byte("corrupt"), 0600))
	_, e = installPrism(root, b)
	must(t, e)
	raw, e := os.ReadFile(exe)
	must(t, e)
	if !bytes.HasPrefix(raw, []byte("MZ")) {
		t.Fatal("portable repair")
	}
}
