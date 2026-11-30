package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// The archive is fetched from the publisher and verified before extracting any file.
func ensurePrism(root string, progress func(string)) (string, error) {
	archive := filepath.Join(root, "cache", "PrismLauncher-"+prismVersion+"-portable.zip")
	data, err := readLocal(archive, 128<<20)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if digest(data) != prismHash {
		progress("Pobieranie oficjalnego Prism Launcher Portable " + prismVersion + "…")
		data, err = download(prismURL, 128<<20)
		if err != nil {
			return "", fmt.Errorf("Pobieranie Prism: %w", err)
		}
		if digest(data) != prismHash {
			return "", errors.New("Suma SHA-256 pobranego Prism nie zgadza się z wydaniem producenta")
		}
		if err = replace(archive, data); err != nil {
			return "", err
		}
	}
	progress("Sprawdzanie plików Prism Portable…")
	return installPrism(root, data)
}

func installPrism(root string, data []byte) (string, error) {
	if digest(data) != prismHash {
		return "", errors.New("Uszkodzone archiwum Prism")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	base := filepath.Join(root, "prism-"+prismVersion)
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !fs.ValidPath(f.Name) || !filepath.IsLocal(filepath.FromSlash(f.Name)) || strings.ContainsAny(f.Name, "\\:") || !f.Mode().IsRegular() {
			return "", errors.New("Nieprawidłowy wpis w Prism Portable")
		}
		path := filepath.Join(base, filepath.FromSlash(f.Name))
		r, err := f.Open()
		if err != nil {
			return "", err
		}
		b, err := limited(r, 128<<20)
		r.Close()
		if err != nil {
			return "", err
		}
		ok, err := matches(path, digest(b))
		if err != nil {
			return "", err
		}
		if !ok {
			if err = replace(path, b); err != nil {
				return "", fmt.Errorf("Zamknij Prism i ponów naprawę: %w", err)
			}
		}
	}
	return filepath.Join(base, "prismlauncher.exe"), nil
}
