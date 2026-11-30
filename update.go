package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Swap only verified files on the same filesystem. Keep the old executable until
// the replacement reports that its window initialized successfully.
func swapLauncher(target, staged, hash string) error {
	ok, e := matches(staged, hash)
	if e != nil {
		return e
	}
	if !ok {
		return errors.New("Nieprawidłowy plik nowego launchera")
	}
	if filepath.Dir(target) != filepath.Dir(staged) {
		return errors.New("Aktualizacja musi być na tym samym dysku")
	}
	backup := target + ".previous"
	if _, e = os.Stat(backup); e == nil {
		return errors.New("Poprzednia aktualizacja wymaga odzyskania")
	}
	if e = os.Rename(target, backup); e != nil {
		return e
	}
	if e = os.Rename(staged, target); e != nil {
		restore := os.Rename(backup, target)
		if restore != nil {
			return errors.Join(e, restore)
		}
		return e
	}
	return nil
}
func restoreLauncher(target string) error {
	failed := target + ".failed-" + time.Now().UTC().Format("20060102-150405.000000000")
	if _, e := os.Stat(target); e == nil {
		if e = os.Rename(target, failed); e != nil {
			return e
		}
	}
	return os.Rename(target+".previous", target)
}
