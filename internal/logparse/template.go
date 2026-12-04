package logparse

import (
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

// Template replaces the variable parts of a message with placeholders:
// addresses, numbers, base32 IDs, hashes, durations, peer IDs, multiaddrs,
// IP addresses, host names with a port, dates and hex. Messages that
// differ only in those parts share a template.
//
// A template holds at most maxTemplate bytes. Template cuts the finished
// template rather than the message. Cutting the message first left a word
// broken at the cut, and a peer ID broken there kept its digits, as in
// "<n>D<n>KooWAb...". Each pair of peer IDs in a long libp2p dial error
// then got a template series of its own.
func Template(msg string) string {
	if len(msg) > maxInput {
		msg = msg[:maxInput]
	}
	return cutTemplate(template(msg))
}

const (
	maxTemplate = 400
	maxInput    = 4096
)

// cutTemplate cuts t to maxTemplate bytes, on a UTF-8 boundary.
func cutTemplate(t string) string {
	if len(t) <= maxTemplate {
		return t
	}
	n := maxTemplate
	for n > 0 && !utf8.RuneStart(t[n]) {
		n--
	}
	return t[:n]
}

func template(msg string) string {
	msg = replaceSpans(msg)
	var b strings.Builder
	b.Grow(len(msg))
	i := 0
	for i < len(msg) {
		c := msg[i]
		if !isWordByte(c) {
			b.WriteByte(c)
			i++
			continue
		}
		// Go's net errors join the local and remote address with "->",
		// as in "dial tcp4 0.0.0.0:4160->192.0.2.1:4160". Without the
		// split the local side kept its trailing "-" and became
		// "<n>.<n>.<n>.<n>:<n>-" rather than "<addr>".
		if arrowAt(msg, i) {
			b.WriteString("->")
			i += 2
			continue
		}
		j := i
		for j < len(msg) && isWordByte(msg[j]) && !arrowAt(msg, j) {
			j++
		}
		b.WriteString(classify(msg[i:j]))
		i = j
	}
	return collapse(b.String())
}

func arrowAt(msg string, i int) bool {
	return msg[i] == '-' && i+1 < len(msg) && msg[i+1] == '>'
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == ':' || c == '/' || c == '-' || c == '_' || c == '+' || c == '=' || c == '@'
}

func classify(w string) string {
	// An IPv6 address can end in "::", which the loop below would take
	// for punctuation.
	if ip, suffix := splitIPv6(w); ip {
		return "<addr>" + suffix
	}
	// Keep trailing sentence punctuation outside the token.
	suffix := ""
	for len(w) > 1 && (w[len(w)-1] == '.' || w[len(w)-1] == ':' || w[len(w)-1] == ',') {
		suffix = string(w[len(w)-1]) + suffix
		w = w[:len(w)-1]
	}
	switch {
	case strings.HasPrefix(w, "/ip4/") || strings.HasPrefix(w, "/ip6/") || strings.HasPrefix(w, "/dns"):
		return "<maddr>" + suffix
	case strings.HasPrefix(w, "12D3KooW") || strings.HasPrefix(w, "Qm") && len(w) == 46:
		return "<peer>" + suffix
	case strings.HasPrefix(w, "http://") || strings.HasPrefix(w, "https://") || strings.HasPrefix(w, "ws://") || strings.HasPrefix(w, "wss://"):
		return "<url>" + suffix
	case isIPPort(w) || isHostPort(w):
		return "<addr>" + suffix
	case isAlgoAddr(w):
		return "<account>" + suffix
	case isBase32ID(w):
		return "<id>" + suffix
	case isNumber(w):
		return "<n>" + suffix
	case isDuration(w):
		return "<dur>" + suffix
	case isHex(w):
		return "<hex>" + suffix
	}
	// key=value pairs keep the key.
	if k, v, ok := strings.Cut(w, "="); ok && v != "" {
		return k + "=" + classify(v) + suffix
	}
	if hasDigitRun(w) && digitShare(w) >= 0.5 {
		return digitsToN(w) + suffix
	}
	return w + suffix
}

func isAlgoAddr(w string) bool { return len(w) == 58 && allBase32(w) }

// isBase32ID wants a digit in shorter words, which keeps upper-case words
// out. libp2p logs DHT keys such as CIQAAAA... that are mostly padding and
// can lack one.
func isBase32ID(w string) bool {
	return len(w) >= 26 && allBase32(w) && (hasDigit(w) || len(w) >= 40)
}

func allBase32(w string) bool {
	for i := 0; i < len(w); i++ {
		c := w[i]
		if !(c >= 'A' && c <= 'Z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

func hasDigit(w string) bool {
	for i := 0; i < len(w); i++ {
		if w[i] >= '0' && w[i] <= '9' {
			return true
		}
	}
	return false
}

func isHex(w string) bool {
	s := strings.TrimPrefix(w, "0x")
	if len(s) < 8 {
		return false
	}
	digit := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digit = true
			continue
		}
		if !(c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return digit || strings.HasPrefix(w, "0x")
}

func isNumber(w string) bool {
	if w == "" {
		return false
	}
	s := strings.TrimLeft(w, "+-")
	dot := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			dot++
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0 && dot <= 3 && s != "."
}

func isDuration(w string) bool {
	units := []string{"ns", "us", "\u00b5s", "ms", "s", "m", "h"}
	for _, u := range units {
		if strings.HasSuffix(w, u) {
			n := strings.TrimSuffix(w, u)
			if n != "" && isNumber(n) {
				return true
			}
			// compound like 1m30.5s
			if n != "" && strings.ContainsAny(n, "hms") && isNumber(strings.Map(func(r rune) rune {
				if r == 'h' || r == 'm' || r == 's' {
					return '0'
				}
				return r
			}, n)) {
				return true
			}
		}
	}
	return false
}

func isIPPort(w string) bool {
	host := w
	if i := strings.LastIndexByte(w, ':'); i > 0 {
		port := w[i+1:]
		if !isNumber(port) || strings.Contains(port, ".") {
			return false
		}
		host = w[:i]
	}
	host = strings.Trim(host, "[]")
	parts := strings.Split(host, ".")
	if len(parts) == 4 {
		for _, p := range parts {
			if p == "" || len(p) > 3 || !isNumber(p) {
				return false
			}
		}
		return true
	}
	return strings.Count(host, ":") >= 2 && isHexish(strings.ReplaceAll(host, ":", ""))
}

// isHostPort matches a DNS name with a port, such as a relay from SRV
// records. Each relay would otherwise get its own template. The name needs
// a dot and an alphabetic last label, and a Go source position such as
// node.go:42 does not count.
func isHostPort(w string) bool {
	i := strings.LastIndexByte(w, ':')
	if i <= 0 {
		return false
	}
	port := w[i+1:]
	if len(port) == 0 || len(port) > 5 || !isNumber(port) || strings.ContainsAny(port, ".+-") {
		return false
	}
	labels := strings.Split(w[:i], ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for j := 0; j < len(l); j++ {
			c := l[j]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	if len(tld) < 2 || tld == "go" {
		return false
	}
	for j := 0; j < len(tld); j++ {
		if c := tld[j]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func isHexish(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func hasDigitRun(w string) bool {
	run := 0
	for i := 0; i < len(w); i++ {
		if w[i] >= '0' && w[i] <= '9' {
			run++
			if run >= 2 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

func digitsToN(w string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c >= '0' && c <= '9' {
			if !in {
				b.WriteString("<n>")
				in = true
			}
			continue
		}
		in = false
		b.WriteByte(c)
	}
	return b.String()
}

// collapse joins repeated placeholders such as "<n> <n> <n>".
func collapse(s string) string {
	for _, p := range []string{"<n> <n>", "<n>, <n>", "<id> <id>"} {
		for strings.Contains(s, p) {
			s = strings.ReplaceAll(s, p, p[:strings.IndexByte(p, '>')+1])
		}
	}
	return s
}

func digitShare(w string) float64 {
	d := 0
	for i := 0; i < len(w); i++ {
		if w[i] >= '0' && w[i] <= '9' {
			d++
		}
	}
	return float64(d) / float64(len(w))
}

// replaceSpans puts placeholders in for the variable parts that the word
// splitter would cut apart: a bracketed IPv6 address with its port, as in
// "[2001:db8::1]:4160", and a date with weekday and month names, as in an
// HTTP Date header. Without it, the halves of an IPv6 address became
// "[<addr>]:<n>" or kept hex digits, and a failed relay handshake that
// logs the response headers got a new template each day.
func replaceSpans(msg string) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(msg); i++ {
		n, ph := 0, ""
		switch c := msg[i]; {
		case c == '[':
			n, ph = bracketAddrLen(msg[i:]), "<addr>"
		case c >= 'A' && c <= 'Z' && (i == 0 || !isWordByte(msg[i-1])):
			n, ph = dateLen(msg[i:]), "<date>"
		}
		if n == 0 {
			continue
		}
		if last == 0 {
			b.Grow(len(msg))
		}
		b.WriteString(msg[last:i])
		b.WriteString(ph)
		i += n - 1
		last = i + 1
	}
	if last == 0 {
		return msg
	}
	b.WriteString(msg[last:])
	return b.String()
}

// bracketAddrLen returns the length of a bracketed IPv6 address and its
// optional port at the start of s, or 0.
func bracketAddrLen(s string) int {
	end := strings.IndexByte(s, ']')
	if end < 3 || end > 50 {
		return 0
	}
	ip, err := netip.ParseAddr(s[1:end])
	if err != nil || !ip.Is6() {
		return 0
	}
	n := end + 1
	if n < len(s) && s[n] == ':' {
		d := 0
		for n+1+d < len(s) && d < 5 && s[n+1+d] >= '0' && s[n+1+d] <= '9' {
			d++
		}
		if d > 0 {
			n += 1 + d
		}
	}
	return n
}

// splitIPv6 reports whether w is an IPv6 address followed by sentence
// punctuation, and returns that punctuation. It wants a digit, so a word
// such as "a::b" stays.
func splitIPv6(w string) (bool, string) {
	if strings.Count(w, ":") < 2 || !hasDigit(w) {
		return false, ""
	}
	for k := len(w); k > 0 && len(w)-k <= 2; k-- {
		if k < len(w) && !strings.ContainsRune(".,:", rune(w[k])) {
			break
		}
		if ip, err := netip.ParseAddr(w[:k]); err == nil && ip.Is6() {
			return true, w[k:]
		}
	}
	return false, ""
}

// dateLayouts are the formats with weekday and month names that Go code
// writes into errors: HTTP Date headers, and time.Time in the C and Unix
// date styles.
var dateLayouts = []string{time.RFC1123Z, time.RFC1123, time.UnixDate, time.ANSIC}

// dateLen returns the length of a date in one of dateLayouts at the start
// of s, or 0. A layout with a zone name also tries one byte more, for
// four-letter zones such as CEST.
func dateLen(s string) int {
	if len(s) < len(time.ANSIC) || s[3] != ',' && s[3] != ' ' {
		return 0
	}
	switch s[:3] {
	case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
	default:
		return 0
	}
	for _, layout := range dateLayouts {
		tries := []int{len(layout)}
		if strings.Contains(layout, "MST") {
			tries = []int{len(layout) + 1, len(layout)}
		}
		for _, n := range tries {
			if n > len(s) {
				continue
			}
			if _, err := time.Parse(layout, s[:n]); err == nil {
				return n
			}
		}
	}
	return 0
}
