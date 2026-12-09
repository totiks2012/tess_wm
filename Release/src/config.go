package main

import (
	"bufio"
	"os"
	"strings"
)

// loadShellConfig reads simple NAME=value lines from a shell-style config
// without executing it. Lines starting with '#' and lines without '=' are
// ignored; an optional leading "export ", matching surrounding quotes and a
// trailing " # comment" are stripped. Missing files are not an error.
func loadShellConfig(path string) (map[string]string, error) {
	values := make(map[string]string)
	if path == "" {
		return values, nil
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return values, nil
		}
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		name = strings.TrimSpace(strings.TrimPrefix(name, "export "))
		if name == "" {
			continue
		}
		raw = strings.TrimSpace(raw)
		if raw != "" && (raw[0] == '"' || raw[0] == '\'') {
			quote := raw[0]
			if end := strings.IndexByte(raw[1:], quote); end >= 0 {
				raw = raw[1 : 1+end]
			} else {
				raw = strings.Trim(raw, string(quote))
			}
		} else if comment := strings.Index(raw, " #"); comment >= 0 {
			raw = strings.TrimSpace(raw[:comment])
		}
		values[name] = raw
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}
