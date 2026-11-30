package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type gameContext struct {
	Schema         int      `json:"schema"`
	Pack           packInfo `json:"pack"`
	Branding       branding `json:"branding"`
	ImageDirectory string   `json:"imageDirectory"`
}
type activeInstance struct {
	ID string `json:"id"`
}

func managedID(p packInfo) string { return instanceID + "-" + p.ID }
func managedPath(root string, p packInfo) string {
	return filepath.Join(root, "dane-prism", "instances", managedID(p))
}
func contextPath(instance string) string {
	return filepath.Join(instance, "minecraft", "config", "rpg-launcher.json")
}
func readContext(instance string) (gameContext, error) {
	var c gameContext
	b, e := readLocal(contextPath(instance), 256<<10)
	if e == nil {
		e = json.Unmarshal(b, &c)
	}
	if e == nil && (c.Schema != 1 || c.Pack.ID != packID(c.Pack)) {
		e = errors.New("Nieprawidłowa konfiguracja paczki")
	}
	return c, e
}
func activePath(root string) string {
	var a activeInstance
	b, e := os.ReadFile(filepath.Join(root, "active-instance.json"))
	if e == nil && json.Unmarshal(b, &a) == nil && strings.HasPrefix(a.ID, instanceID+"-") && hashPattern.MatchString(strings.TrimPrefix(a.ID, instanceID+"-")) {
		return filepath.Join(root, "dane-prism", "instances", a.ID)
	}
	return instancePath(root)
}
func markActive(root string, p packInfo) error {
	b, _ := json.Marshal(activeInstance{managedID(p)})
	return replace(filepath.Join(root, "active-instance.json"), b)
}
func unexpectedMods(instance string, allowed map[string]string) ([]string, error) {
	dir := filepath.Join(instance, "minecraft", "mods")
	entries, e := os.ReadDir(dir)
	if errors.Is(e, fs.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var found []string
	for _, f := range entries {
		// Fabric also discovers mods in subdirectories. No unknown entry is silently retained.
		if _, ok := allowed[f.Name()]; !ok || f.Type()&os.ModeSymlink != 0 || f.IsDir() {
			found = append(found, f.Name())
		}
	}
	sort.Strings(found)
	return found, nil
}
func rejectExtras(instance string, allowed map[string]string) error {
	names, e := unexpectedMods(instance, allowed)
	if e != nil {
		return e
	}
	if len(names) > 0 {
		return fmt.Errorf("Dodatkowe mody: %s. Użyj „Odłóż dodatkowe mody”, aby zachować je poza paczką", strings.Join(names, ", "))
	}
	return nil
}
func quarantineExtras(root, instance string, allowed map[string]string) error {
	names, e := unexpectedMods(instance, allowed)
	if e != nil {
		return e
	}
	dir := filepath.Join(root, "odlozone-mody", time.Now().UTC().Format("20060102-150405.000000000"))
	if len(names) == 0 {
		return nil
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	for _, name := range names {
		if e = os.Rename(filepath.Join(instance, "minecraft", "mods", name), filepath.Join(dir, name)); e != nil {
			return e
		}
	}
	return nil
}
func copyPlayerFile(src, dst string) error {
	st, e := os.Lstat(src)
	if errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("Nie kopiuję dowiązania lub nietypowego pliku: %s", filepath.Base(src))
	}
	b, e := readLocal(src, 64<<20)
	if e != nil {
		return e
	}
	return replace(dst, b)
}
func copyPlayerTree(src, dst string) error {
	if _, e := os.Lstat(src); errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("Dane gracza zawierają dowiązanie")
		}
		rel, e := filepath.Rel(src, path)
		if e != nil {
			return e
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		return copyPlayerFile(path, target)
	})
}
func migratePreferences(previous, next string, p packInfo) error {
	old, e := readContext(previous)
	sameGame := e == nil && old.Pack.Game == p.Game
	// The unpublished v1 instance has no context; use its explicit component metadata.
	if e != nil {
		var c components
		b, err := os.ReadFile(filepath.Join(previous, "mmc-pack.json"))
		if err == nil && json.Unmarshal(b, &c) == nil {
			for _, v := range c.Items {
				if v.UID == "net.minecraft" {
					sameGame = v.Version == p.Game
				}
			}
		}
	}
	if !sameGame {
		return nil
	}
	src := filepath.Join(previous, "minecraft")
	dst := filepath.Join(next, "minecraft")
	if e = copyPlayerFile(filepath.Join(src, "options.txt"), filepath.Join(dst, "options.txt")); e != nil {
		return e
	}
	entries, e := os.ReadDir(filepath.Join(src, "config"))
	if errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	for _, f := range entries {
		if !strings.HasPrefix(f.Name(), "rpg-") || f.Name() == "rpg-launcher.json" {
			continue
		}
		from := filepath.Join(src, "config", f.Name())
		to := filepath.Join(dst, "config", f.Name())
		if f.IsDir() {
			e = copyPlayerTree(from, to)
		} else {
			e = copyPlayerFile(from, to)
		}
		if e != nil {
			return e
		}
	}
	return nil
}
func prepareManaged(root string, m channelManifest, blob []byte, imageDir string) (string, error) {
	p := m.Pack
	files, e := unpackVerified(blob, p.ArchiveSha256, p.Files, packLimit)
	if e != nil {
		return "", e
	}
	previous := activePath(root)
	if c, err := readContext(previous); err == nil {
		if e = rejectExtras(previous, c.Pack.Files); e != nil {
			return "", e
		}
	}
	target := managedPath(root, p)
	if e = rejectExtras(target, p.Files); e != nil {
		return "", e
	}
	if _, e = os.Stat(target); errors.Is(e, fs.ErrNotExist) {
		parent := filepath.Dir(target)
		if e = os.MkdirAll(parent, 0755); e != nil {
			return "", e
		}
		// Staging is outside instances: Prism must never see half an instance.
		stage, err := os.MkdirTemp(filepath.Dir(parent), "prepare-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(stage)
		for name, b := range files {
			if e = replace(filepath.Join(stage, "minecraft", "mods", name), b); e != nil {
				return "", e
			}
		}
		if e = migratePreferences(previous, stage, p); e != nil {
			return "", e
		}
		if e = ensureComponents(stage, p, replace); e != nil {
			return "", e
		}
		if e = replace(filepath.Join(stage, "instance.cfg"), []byte("[General]\nInstanceType=OneSix\nname="+m.Branding.Name+"\n")); e != nil {
			return "", e
		}
		c := gameContext{1, p, m.Branding, imageDir}
		b, _ := json.Marshal(c)
		if e = replace(contextPath(stage), b); e != nil {
			return "", e
		}
		if e = os.Rename(stage, target); e != nil {
			return "", e
		}
	} else if e != nil {
		return "", e
	} else {
		for name, b := range files {
			path := filepath.Join(target, "minecraft", "mods", name)
			ok, err := matches(path, p.Files[name])
			if err != nil {
				return "", err
			}
			if !ok {
				if e = replace(path, b); e != nil {
					return "", e
				}
			}
		}
		if e = ensureComponents(target, p, replace); e != nil {
			return "", e
		}
	}
	b, _ := json.Marshal(gameContext{1, p, m.Branding, imageDir})
	if e = replace(contextPath(target), b); e != nil {
		return "", e
	}
	return target, verifyManaged(target)
}
func verifyManaged(instance string) error {
	c, e := readContext(instance)
	if e != nil {
		return e
	}
	raw, _ := json.Marshal(c.Pack)
	if _, e = parsePack(raw); e != nil {
		return e
	}
	if e = rejectExtras(instance, c.Pack.Files); e != nil {
		return e
	}
	for name, hash := range c.Pack.Files {
		path := filepath.Join(instance, "minecraft", "mods", name)
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return errors.New("Mod nie jest zwykłym plikiem")
		}
		ok, err := matches(path, hash)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("Mod %s wymaga naprawy", name)
		}
	}
	var components components
	b, e := os.ReadFile(filepath.Join(instance, "mmc-pack.json"))
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, &components); e != nil {
		return e
	}
	wanted := map[string]string{"net.minecraft": c.Pack.Game, "net.fabricmc.fabric-loader": c.Pack.Loader}
	seen := map[string]bool{}
	for _, v := range components.Items {
		if seen[v.UID] {
			return errors.New("Powtórzony składnik gry")
		}
		seen[v.UID] = true
		if expected, ok := wanted[v.UID]; ok {
			if expected != v.Version {
				return errors.New("Niezgodna wersja gry lub Fabric")
			}
			delete(wanted, v.UID)
		} else if v.UID != "org.lwjgl3" && v.UID != "net.fabricmc.intermediary" {
			return errors.New("Niedozwolony składnik instancji")
		}
	}
	if len(wanted) > 0 {
		return errors.New("Brak Minecrafta lub Fabric")
	}
	return nil
}
