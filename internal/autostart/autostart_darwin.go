//go:build darwin

package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	darwinLabel     = "com.agent-ssh-proxy"
	darwinPlistName = "com.agent-ssh-proxy.plist"
)

type darwinController struct {
	exePath   string
	args      []string
	plistPath string
}

func newController(exePath string, args []string) (Controller, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("autostart: determine home directory: %w", err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", darwinPlistName)
	return newDarwinController(exePath, args, plistPath), nil
}

func newDarwinController(exePath string, args []string, plistPath string) *darwinController {
	return &darwinController{
		exePath:   exePath,
		args:      append([]string(nil), args...),
		plistPath: plistPath,
	}
}

// renderLaunchAgentPlist renders the LaunchAgent property list. RunAtLoad
// starts the binary at the next login; launchctl is not invoked.
func renderLaunchAgentPlist(exePath string, args []string) string {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n")
	b.WriteString("<dict>\n")
	b.WriteString("\t<key>Label</key>\n")
	b.WriteString("\t<string>" + xmlEscape(darwinLabel) + "</string>\n")
	b.WriteString("\t<key>ProgramArguments</key>\n")
	b.WriteString("\t<array>\n")
	all := append([]string{exePath}, args...)
	for _, arg := range all {
		b.WriteString("\t\t<string>" + xmlEscape(arg) + "</string>\n")
	}
	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>RunAtLoad</key>\n")
	b.WriteString("\t<true/>\n")
	b.WriteString("</dict>\n")
	b.WriteString("</plist>\n")
	return b.String()
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

// parsePlistProgramArguments extracts the ProgramArguments string array. The
// second result is false when no such array is present.
func parsePlistProgramArguments(data []byte) ([]string, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		args      []string
		found     bool
		inKey     bool
		inArray   bool
		inString  bool
		lastKey   string
		keyBuf    strings.Builder
		stringBuf strings.Builder
	)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				inKey = true
				keyBuf.Reset()
			case "array":
				if !found && lastKey == "ProgramArguments" {
					found = true
					inArray = true
					args = []string{}
				}
			case "string":
				if inArray {
					inString = true
					stringBuf.Reset()
				}
			}
		case xml.CharData:
			if inKey {
				keyBuf.Write(t)
			} else if inString {
				stringBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				inKey = false
				lastKey = strings.TrimSpace(keyBuf.String())
			case "string":
				if inString {
					args = append(args, stringBuf.String())
					inString = false
				}
			case "array":
				if inArray {
					inArray = false
				}
			}
		}
	}
	return args, found, nil
}

func (c *darwinController) Inspect() (Status, error) {
	current := joinCommand(c.exePath, c.args)
	st := Status{
		Supported:      true,
		Mechanism:      MechanismMacOSLaunchAgent,
		CurrentCommand: current,
	}
	data, err := os.ReadFile(c.plistPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return Status{}, fmt.Errorf("autostart: read launch agent plist: %w", err)
	}
	args, ok, err := parsePlistProgramArguments(data)
	if err != nil || !ok || len(args) == 0 {
		// A malformed plist carries no trustworthy registration; Enable
		// overwrites it.
		return st, nil
	}
	registered := joinCommand(args[0], args[1:])
	st.Enabled = true
	st.Command = registered
	st.Stale = registered != current
	return st, nil
}

func (c *darwinController) Enable() (Status, error) {
	if err := checkTransientExe(c.exePath); err != nil {
		return Status{}, err
	}
	if err := os.MkdirAll(filepath.Dir(c.plistPath), 0o755); err != nil {
		return Status{}, fmt.Errorf("autostart: create launch agents directory: %w", err)
	}
	content := renderLaunchAgentPlist(c.exePath, c.args)
	if err := os.WriteFile(c.plistPath, []byte(content), 0o644); err != nil {
		return Status{}, fmt.Errorf("autostart: write launch agent plist: %w", err)
	}
	return c.Inspect()
}

func (c *darwinController) Disable() (Status, error) {
	if err := os.Remove(c.plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, fmt.Errorf("autostart: remove launch agent plist: %w", err)
	}
	return c.Inspect()
}
