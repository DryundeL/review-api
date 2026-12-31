// Package profanity finds obscene words in user texts with a dictionary of root patterns.
package profanity

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxWordLen = 64
	maskRunes  = "*@#$"
	// fewer one-letter words in a row are ordinary prepositions and conjunctions
	minSpacedLetters = 3
)

// lookalikes are Latin and Ukrainian letters written in place of Russian ones.
var lookalikes = map[rune]rune{
	'a': 'а', 'e': 'е', 'o': 'о', 'p': 'р', 'c': 'с', 'y': 'у', 'x': 'х', 'k': 'к', 'm': 'м', 't': 'т',
	'b': 'в', 'h': 'н', 'i': 'и', 'і': 'и',
}

// char is a rune of the normalized text and the bytes of the original it came from.
type char struct {
	r          rune
	start, end int
}

// token is a run of chars that is compared with the dictionary as one word.
type token struct {
	chars []char
	// before is the only char between this token and the previous one, 0 if there are none or several.
	before rune
	form   string
}

// Find returns the first obscene word as it is written in text, at most 64 characters of it.
func Find(text string) (string, bool) {
	chars, normalized := normalize(text)
	for _, fragment := range fragments {
		if at := strings.Index(normalized, fragment); at >= 0 {
			from := utf8.RuneCountInString(normalized[:at])
			return original(text, chars[from:from+utf8.RuneCountInString(fragment)]), true
		}
	}
	tokens := joinSpaced(split(chars))
	allowed := excepted(tokens)
	for i, t := range tokens {
		if !allowed[i] && obscene(t.form) {
			return original(text, t.chars), true
		}
	}
	return "", false
}

func normalize(text string) ([]char, string) {
	chars := make([]char, 0, len(text))
	var out strings.Builder
	out.Grow(len(text))
	var it norm.Iter
	it.InitString(norm.NFKC, text)
	for !it.Done() {
		start := it.Pos()
		segment := it.Next()
		end := it.Pos()
		for len(segment) > 0 {
			r, size := utf8.DecodeRune(segment)
			segment = segment[size:]
			if unicode.In(r, unicode.Cf, unicode.Mn) {
				continue
			}
			r = unicode.ToLower(r)
			if r == 'ё' || r == 'є' {
				r = 'е'
			}
			chars = append(chars, char{r, start, end})
			out.WriteRune(r)
		}
	}
	return chars, out.String()
}

func original(text string, chars []char) string {
	word := text[chars[0].start:chars[len(chars)-1].end]
	if utf8.RuneCountInString(word) > maxWordLen {
		word = string([]rune(word)[:maxWordLen])
	}
	return word
}

func isMask(r rune) bool { return strings.ContainsRune(maskRunes, r) }

// split cuts the text into words without the mask characters around them.
func split(chars []char) []token {
	var tokens []token
	previous := -1
	for i := 0; i < len(chars); {
		from := i
		for i < len(chars) && (unicode.IsLetter(chars[i].r) || unicode.IsDigit(chars[i].r) || isMask(chars[i].r)) {
			i++
		}
		if from == i {
			i++
			continue
		}
		to := i
		for from < to && isMask(chars[from].r) {
			from++
		}
		for from < to && isMask(chars[to-1].r) {
			to--
		}
		if from < to {
			t := newToken(chars[from:to:to])
			if previous >= 0 && from-previous == 1 {
				t.before = chars[previous].r
			}
			tokens = append(tokens, t)
			previous = to
		}
	}
	return tokens
}

// joinSpaced turns letters written apart ("х у й", "х.у.й") into one word.
func joinSpaced(tokens []token) []token {
	out := tokens[:0:0]
	for i := 0; i < len(tokens); {
		to := i + 1
		for to < len(tokens) && isLetter(tokens[to-1]) && isLetter(tokens[to]) && strings.ContainsRune(" .-_", tokens[to].before) {
			to++
		}
		if to-i < minSpacedLetters {
			out = append(out, tokens[i:to]...)
		} else {
			letters := make([]char, 0, to-i)
			for _, t := range tokens[i:to] {
				letters = append(letters, t.chars...)
			}
			out = append(out, newToken(letters))
		}
		i = to
	}
	return out
}

func isLetter(t token) bool { return len(t.chars) == 1 && unicode.IsLetter(t.chars[0].r) }

func newToken(chars []char) token {
	cyrillic := false
	for _, c := range chars {
		if unicode.Is(unicode.Cyrillic, c.r) {
			cyrillic = true
			break
		}
	}
	form := make([]rune, 0, len(chars))
	for i := 0; i < len(chars); {
		r, from := chars[i].r, i
		for i < len(chars) && chars[i].r == r {
			i++
		}
		count := i - from
		if count > 2 && unicode.IsLetter(r) {
			count = 1
		}
		if same, ok := lookalikes[r]; ok && cyrillic {
			r = same
		}
		for range count {
			form = append(form, r)
		}
	}
	return token{chars: chars, form: string(form)}
}

func obscene(form string) bool {
	letters, digits := 0, 0
	cyrillic := false
	for _, r := range form {
		if unicode.IsDigit(r) {
			// "36кг": two digits in a row are a number, not masked letters
			if digits++; digits > 1 {
				return false
			}
			continue
		}
		digits = 0
		if unicode.IsLetter(r) {
			letters++
			cyrillic = cyrillic || unicode.Is(unicode.Cyrillic, r)
		}
	}
	if letters < 2 {
		return false
	}
	if cyrillic {
		return cyrillicRE.MatchString(form)
	}
	return latinRE.MatchString(form)
}

// excepted marks the tokens covered by an exception.
func excepted(tokens []token) []bool {
	allowed := make([]bool, len(tokens))
	for i, t := range tokens {
	next:
		for _, words := range exceptionsByFirst[t.form] {
			if i+len(words) > len(tokens) {
				continue
			}
			for j, word := range words {
				if tokens[i+j].form != word {
					continue next
				}
			}
			for j := range words {
				allowed[i+j] = true
			}
		}
	}
	return allowed
}
