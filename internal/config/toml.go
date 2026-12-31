package config

// This is a deliberately small, strict reader for the application's documented
// TOML settings: tables, arrays of server tables, basic/literal strings,
// booleans and integer server slots. Keeping it in the standard library means
// the offline Docker and Debian builds need no downloaded dependencies.
// Unsupported TOML constructs fail explicitly instead of being ignored.

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// readTOMLConfig mutates only the supplied Config. No secrets are logged or
// included in parser errors. The caller decides whether a missing file is OK.
func readTOMLConfig(c *Config, filename string) error {
	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 128*1024)
	section := ""
	serverIndex := -1
	seen := make(map[string]bool)
	slots := make(map[int]bool)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line, e := stripTOMLComment(scanner.Text())
		if e != nil {
			return fmt.Errorf("config.toml line %d: %w", lineNumber, e)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			if strings.TrimSpace(line[2:len(line)-2]) != "servers" {
				return fmt.Errorf("config.toml line %d: unsupported array of tables", lineNumber)
			}
			if len(c.Servers) >= 15 {
				return fmt.Errorf("config.toml line %d: at most 15 remote servers are supported", lineNumber)
			}
			c.Servers = append(c.Servers, ServerSeed{Slot: len(c.Servers) + 1, Role: "secondary"})
			serverIndex = len(c.Servers) - 1
			section = "servers"
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			table := strings.TrimSpace(line[1 : len(line)-1])
			if table != "panel" && table != "api" && table != "multiserver" {
				return fmt.Errorf("config.toml line %d: unsupported table", lineNumber)
			}
			section = table
			serverIndex = -1
			continue
		}
		key, raw, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" || strings.TrimSpace(raw) == "" || section == "" {
			return fmt.Errorf("config.toml line %d: expected key = value inside a table", lineNumber)
		}
		keyID := section + "." + key
		if section == "servers" {
			keyID = fmt.Sprintf("servers[%d].%s", serverIndex, key)
		}
		if seen[keyID] {
			return fmt.Errorf("config.toml line %d: duplicate key %s", lineNumber, keyID)
		}
		seen[keyID] = true
		value, kind, e := parseTOMLValue(strings.TrimSpace(raw))
		if e != nil {
			return fmt.Errorf("config.toml line %d (%s): %w", lineNumber, keyID, e)
		}
		if e = assignTOML(c, section, serverIndex, key, value, kind); e != nil {
			return fmt.Errorf("config.toml line %d (%s): %w", lineNumber, keyID, e)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read config.toml: %w", err)
	}
	for i := range c.Servers {
		slot := c.Servers[i].Slot
		if slot < 1 || slot > 15 || slots[slot] {
			return fmt.Errorf("config.toml: duplicate or invalid server slot %d", slot)
		}
		slots[slot] = true
	}
	return nil
}

// A # inside a quoted token is not a comment. Only # outside quotes is.
func stripTOMLComment(line string) (string, error) {
	quote := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote == '"' && escaped {
			escaped = false
			continue
		}
		if quote == '"' && ch == '\\' {
			escaped = true
			continue
		}
		if quote == 0 && (ch == '"' || ch == '\'') {
			quote = ch
			continue
		}
		if quote != 0 && ch == quote {
			quote = 0
			continue
		}
		if quote == 0 && ch == '#' {
			return line[:i], nil
		}
	}
	if quote != 0 || escaped {
		return "", fmt.Errorf("unterminated string")
	}
	return line, nil
}

func parseTOMLValue(raw string) (value, kind string, err error) {
	if len(raw) == 0 {
		return "", "", fmt.Errorf("empty value")
	}
	if raw[0] == '"' {
		if len(raw) < 2 || raw[len(raw)-1] != '"' {
			return "", "", fmt.Errorf("expected quoted string")
		}
		for i := 1; i < len(raw)-1; i++ {
			if raw[i] != '\\' {
				continue
			}
			i++
			if i >= len(raw)-1 || !strings.ContainsRune("\\\"bfnrtuU", rune(raw[i])) {
				return "", "", fmt.Errorf("unsupported string escape")
			}
		}
		v, e := strconv.Unquote(raw)
		if e != nil {
			return "", "", fmt.Errorf("invalid quoted string")
		}
		return v, "string", nil
	}
	if raw[0] == '\'' {
		if len(raw) < 2 || raw[len(raw)-1] != '\'' || strings.Contains(raw[1:len(raw)-1], "'") {
			return "", "", fmt.Errorf("invalid literal string")
		}
		return raw[1 : len(raw)-1], "string", nil
	}
	if raw == "true" || raw == "false" {
		return raw, "bool", nil
	}
	if _, e := strconv.Atoi(raw); e == nil {
		return raw, "integer", nil
	}
	return "", "", fmt.Errorf("expected string, boolean, or integer")
}

func assignTOML(c *Config, section string, index int, key, value, kind string) error {
	require := func(expected string) error {
		if kind != expected {
			return fmt.Errorf("expected %s value", expected)
		}
		return nil
	}
	switch section {
	case "panel":
		switch key {
		case "listen":
			if err := require("string"); err != nil {
				return err
			}
			c.Listen = value
		case "username":
			if err := require("string"); err != nil {
				return err
			}
			c.Username = value
		case "password":
			if err := require("string"); err != nil {
				return err
			}
			c.Password = value
		case "password_file":
			if err := require("string"); err != nil {
				return err
			}
			c.PasswordFile = value
		case "session_key_file":
			if err := require("string"); err != nil {
				return err
			}
			c.SessionKeyFile = value
		case "retention_days":
			if err := require("integer"); err != nil {
				return err
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 365 {
				return fmt.Errorf("retention_days must be 1..365")
			}
			c.RetentionDays = n
		case "nodes_dir":
			if err := require("string"); err != nil {
				return err
			}
			c.NodesDir = value
		case "cookie_secure":
			if err := require("bool"); err != nil {
				return err
			}
			c.CookieSecure = value == "true"
		case "trusted_proxies":
			if err := require("string"); err != nil {
				return err
			}
			list, err := parseProxies(value)
			if err != nil {
				return err
			}
			c.TrustedProxies = list
		case "session_auto":
			if err := require("bool"); err != nil {
				return err
			}
			c.SessionAuto = value == "true"
		default:
			return fmt.Errorf("unknown setting")
		}
	case "api":
		switch key {
		case "url":
			if err := require("string"); err != nil {
				return err
			}
			c.APIURL = value
		case "socket":
			if err := require("string"); err != nil {
				return err
			}
			c.APISocket = value
		case "token":
			if err := require("string"); err != nil {
				return err
			}
			c.APIToken = value
		case "token_file":
			if err := require("string"); err != nil {
				return err
			}
			c.TokenFile = value
		case "allow_insecure_http":
			if err := require("bool"); err != nil {
				return err
			}
			c.AllowInsecureHTTP = value == "true"
		default:
			return fmt.Errorf("unknown setting")
		}
	case "multiserver":
		switch key {
		case "enabled":
			if err := require("bool"); err != nil {
				return err
			}
			c.MultiServer = value == "true"
			c.MultiServerExplicit = true
		case "local_name":
			if err := require("string"); err != nil {
				return err
			}
			c.LocalName = value
		case "local_role":
			if err := require("string"); err != nil {
				return err
			}
			c.LocalRole = value
			c.LocalRoleExplicit = true
		default:
			return fmt.Errorf("unknown setting")
		}
	case "servers":
		if index < 0 || index >= len(c.Servers) {
			return fmt.Errorf("missing [[servers]] table")
		}
		s := &c.Servers[index]
		switch key {
		case "slot":
			if err := require("integer"); err != nil {
				return err
			}
			n, _ := strconv.Atoi(value)
			s.Slot = n
		case "name":
			if err := require("string"); err != nil {
				return err
			}
			s.Name = value
		case "role":
			if err := require("string"); err != nil {
				return err
			}
			s.Role = value
		case "url":
			if err := require("string"); err != nil {
				return err
			}
			s.URL = value
		case "token":
			if err := require("string"); err != nil {
				return err
			}
			s.Token = value
		case "token_file":
			if err := require("string"); err != nil {
				return err
			}
			s.TokenFile = value
		default:
			return fmt.Errorf("unknown setting")
		}
	default:
		return fmt.Errorf("unknown table")
	}
	return nil
}
