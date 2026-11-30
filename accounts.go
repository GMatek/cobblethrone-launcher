package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

var playerNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

func prismProfiles(root string) ([]string, error) {
	// Decode only display names. Never persist or log the account document.
	var data struct {
		Accounts []struct {
			Type    string `json:"type"`
			Profile struct {
				Name string `json:"name"`
			} `json:"profile"`
			MinecraftProfile struct {
				Name string `json:"name"`
			} `json:"minecraftProfile"`
		} `json:"accounts"`
	}
	b, e := os.ReadFile(filepath.Join(root, "dane-prism", "accounts.json"))
	if errors.Is(e, fs.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &data); e != nil {
		return nil, errors.New("Prism zapisuje konta; zamknij jego okno i ponów")
	}
	set := map[string]bool{}
	for _, a := range data.Accounts {
		if a.Type == "Offline" || a.Type == "offline" {
			continue
		}
		name := a.Profile.Name
		if name == "" {
			name = a.MinecraftProfile.Name
		}
		if playerNamePattern.MatchString(name) {
			set[name] = true
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
