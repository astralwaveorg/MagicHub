package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Only this projection may reach the UI. Position counts source entries, including
// rejected entries, and ignores comments and blank lines in URI subscriptions.
type ImportIssue struct {
	Position int
	Name     string `json:",omitempty"`
	Protocol string `json:",omitempty"`
	SameAs   int    `json:",omitempty"`
}

type importIssues map[string][]ImportIssue

func (r importIssues) add(reason string, item ImportIssue) { r[reason] = append(r[reason], item) }
func (r importIssues) counts() map[string]int {
	if len(r) == 0 {
		return nil
	}
	counts := make(map[string]int, len(r))
	for reason, items := range r {
		counts[reason] = len(items)
	}
	return counts
}

var opaqueLabel = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)

func issueLabel(name string, private []string) string {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 180 || opaqueLabel.MatchString(name) || uuid.MatchString(name) {
		return ""
	}
	for _, s := range private {
		if s != "" && (strings.EqualFold(name, s) || (len(s) >= 4 && strings.Contains(strings.ToLower(name), strings.ToLower(s)))) {
			return ""
		}
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.So, r) && !strings.ContainsRune(" _-·｜|()（）[]【】倍：，、", r) {
			return ""
		}
	}
	return name
}
func issueProtocol(s string) string {
	if s == "hy2" {
		return "hysteria2"
	}
	if _, ok := protocolFields[s]; ok {
		return s
	}
	return ""
}
func proxyIssue(pos int, m Proxy) ImportIssue {
	var private []string
	for _, k := range []string{"server", "password", "uuid", "private-key", "public-key", "pre-shared-key", "obfs-password", "sni", "servername"} {
		private = append(private, str(m, k))
	}
	return ImportIssue{Position: pos, Protocol: issueProtocol(str(m, "type")), Name: issueLabel(str(m, "name"), private)}
}
func uriIssue(pos int, line string) ImportIssue {
	item := ImportIssue{Position: pos}
	scheme, _, _ := strings.Cut(line, "://")
	item.Protocol = issueProtocol(scheme)
	if item.Protocol == "" {
		return item
	}
	if scheme == "vmess" {
		if b, err := decode64(strings.TrimPrefix(line, "vmess://")); err == nil {
			var m struct{ PS, Add, ID string }
			if json.Unmarshal(b, &m) == nil {
				item.Name = issueLabel(m.PS, []string{m.Add, m.ID})
			}
		}
		return item
	}
	u, e := url.Parse(line)
	if e != nil {
		return item
	}
	private := []string{u.Hostname()}
	if u.User != nil {
		private = append(private, u.User.Username())
		if p, ok := u.User.Password(); ok {
			private = append(private, p)
		}
	}
	for _, values := range u.Query() {
		private = append(private, values...)
	}
	item.Name = issueLabel(u.Fragment, private)
	return item
}
