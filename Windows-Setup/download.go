package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func download(ctx context.Context, source, target string, hosts map[string]bool, max int64) (string, error) {
	validateURL := func(u *url.URL) bool {
		return u.Scheme == "https" && u.User == nil && hosts[u.Host]
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil || !validateURL(req.URL) {
		return "", fmt.Errorf("unexpected download source")
	}
	client := &http.Client{Timeout: 8 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !validateURL(req.URL) {
			return fmt.Errorf("unexpected download redirect")
		}
		return nil
	}}
	response, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > max {
		return "", fmt.Errorf("download rejected (HTTP %d)", response.StatusCode)
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, max+1))
	closeErr := file.Close()
	switch {
	case copyErr != nil:
		return "", copyErr
	case closeErr != nil:
		return "", closeErr
	case written == 0 || written > max || (response.ContentLength >= 0 && written != response.ContentLength):
		return "", fmt.Errorf("download was incomplete or exceeded its size limit")
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func extractedPath(directory, name string) (string, error) {
	// Check both slash conventions before passing a path to Windows.
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.Contains(name, ":") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", fmt.Errorf("unsafe path in Node.js archive")
	}
	for _, component := range strings.Split(name, "/") {
		if component == ".." {
			return "", fmt.Errorf("unsafe path in Node.js archive")
		}
	}
	return filepath.Join(directory, filepath.FromSlash(name)), nil
}

func extractNodeArchive(archive, directory string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	var total uint64
	for _, entry := range reader.File {
		if entry.UncompressedSize64 > 400<<20 || total > (400<<20)-entry.UncompressedSize64 {
			return fmt.Errorf("unexpected Node.js archive size")
		}
		total += entry.UncompressedSize64
		target, err := extractedPath(directory, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unexpected entry in Node.js archive")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		if err := extractNodeFile(entry, target); err != nil {
			return err
		}
	}
	return nil
}

func extractNodeFile(entry *zip.File, target string) error {
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	destination, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(destination, io.LimitReader(source, int64(entry.UncompressedSize64)+1))
	closeErr := destination.Close()
	if copyErr != nil {
		return copyErr
	}
	if uint64(written) != entry.UncompressedSize64 {
		return fmt.Errorf("incomplete Node.js archive entry")
	}
	return closeErr
}
