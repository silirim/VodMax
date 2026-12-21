package epg

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"strconv"
	"unicode/utf8"
)

// cleaner makes a guide readable by encoding/xml, which refuses the whole
// document (Strict or not) for one character that XML does not allow or
// one byte that is not UTF-8: a single bad description of a provider lost
// tens of MB of guide. Characters not allowed, written as they are or as a
// reference ("&#11;"), become a space; invalid UTF-8 becomes U+FFFD, only
// in guides that are UTF-8 (elsewhere those bytes are letters).
type cleaner struct {
	r    *bufio.Reader
	utf8 bool
	out  []byte // ready, not yet read
	err  error
}

var xmlEncoding = regexp.MustCompile(`^[^<]*<\?xml[^>]*\sencoding=["']([^"']*)["']`)

func newCleaner(r io.Reader) *cleaner {
	c := &cleaner{r: bufio.NewReader(r), utf8: true}
	head, _ := c.r.Peek(512) // an error comes back at the first read
	if m := xmlEncoding.FindSubmatch(head); m != nil && len(m[1]) > 0 {
		c.utf8 = isUTF8(alnum(string(m[1])))
	}
	return c
}

func (c *cleaner) Read(p []byte) (int, error) {
	for len(c.out) < len(p) && c.err == nil {
		c.next()
	}
	n := copy(p, c.out)
	c.out = c.out[:copy(c.out, c.out[n:])]
	if n == 0 {
		return 0, c.err
	}
	return n, nil
}

// next moves one character to out.
func (c *cleaner) next() {
	var r rune
	if c.utf8 {
		r, _, c.err = c.r.ReadRune() // U+FFFD for an invalid byte
	} else {
		var b byte
		b, c.err = c.r.ReadByte()
		r = rune(b)
	}
	if c.err != nil {
		return
	}
	if r == '&' {
		if n := c.badReference(); n > 0 {
			c.r.Discard(n)
			r = ' '
		}
	}
	switch {
	case !allowed(r):
		c.out = append(c.out, ' ')
	case c.utf8:
		c.out = utf8.AppendRune(c.out, r)
	default:
		c.out = append(c.out, byte(r))
	}
}

// badReference is the length, after the "&", of a numeric reference to a
// character not allowed; 0 for anything else.
func (c *cleaner) badReference() int {
	ref, _ := c.r.Peek(16)
	end := bytes.IndexByte(ref, ';')
	if end < 2 || ref[0] != '#' {
		return 0
	}
	digits, base := string(ref[1:end]), 10
	if digits[0] == 'x' {
		digits, base = digits[1:], 16
	}
	n, err := strconv.ParseUint(digits, base, 31)
	if err != nil || allowed(rune(n)) {
		return 0
	}
	return end + 1
}

// allowed tells whether XML 1.0 allows r. Surrogates and numbers above
// U+10FFFF, possible only in references, are left to encoding/xml, which
// accepts them.
func allowed(r rune) bool {
	return r >= 0x20 && r != 0xFFFE && r != 0xFFFF || r == '\t' || r == '\n' || r == '\r'
}
