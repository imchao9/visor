package protocol

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var webLink = regexp.MustCompile("(?i)https?://[^\\s<>「」【】《》。，！？、；：）‘’“”\"'\\\\]+")
var dnsLabel = regexp.MustCompile("(?i)^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func ValidWebURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(raw, " \\\"'<>") {
		return false
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return false
		}
	}
	h := u.Hostname()
	if net.ParseIP(h) != nil {
		return true
	}
	if len(h) > 253 || strings.ContainsAny(u.Host, "[]") {
		return false
	}
	for _, s := range strings.Split(h, ".") {
		if !dnsLabel.MatchString(s) {
			return false
		}
	}
	return true
}

func FirstWebURL(text string) string {
	for _, m := range webLink.FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.ContainsAny(text[m[0]-1:m[0]], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_/:=.-") {
			continue
		}
		s := strings.TrimRight(text[m[0]:m[1]], ".,!?;:")
		parens := strings.Count(s, ")") - strings.Count(s, "(")
		brackets := strings.Count(s, "]") - strings.Count(s, "[")
	trim:
		for len(s) > 0 {
			switch {
			case strings.HasSuffix(s, ")") && parens > 0:
				parens--
			case strings.HasSuffix(s, "]") && brackets > 0:
				brackets--
			case strings.HasSuffix(s, "}"):
			default:
				break trim
			}
			s = s[:len(s)-1]
		}
		if ValidWebURL(s) {
			return s
		}
	}
	return ""
}
