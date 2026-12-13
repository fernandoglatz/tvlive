package vodinfo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"maps"
	"strings"
	"sync"
	"unicode"
)

// The guide has some titles with every accented letter turned into "?" in its own data
// ("trai??o", "COM?DIA"): Repair puts the letters back from a Portuguese word list.
//
// ptwords.txt.gz is every word with an accented letter of Debian's wbrazilian word list
// (/usr/share/dict/brazilian, GPL-2, by Ricardo Ueda Karpischek and others), lowercased.
//
//go:embed ptwords.txt.gz
var ptWordsGz []byte

// preferred settles the damaged shapes the word list fills more than one way, for the
// words a synopsis is likely to have.
var preferred = map[string]string{
	"d?": "dá", "f?": "fé", "l?": "lá", "p?": "pé", "s?": "só", "v?": "vê", "?s": "às",
	"at?": "até", "av?": "avó", "ch?": "chá", "c?o": "cão", "d?o": "dão", "ir?": "irá", "m?s": "mês", "m?o": "mão",
	"pr?": "pré", "p?s": "pés", "s?o": "são", "s?s": "sós", "v?s": "vós", "v?o": "vão",
	"av?s": "avós", "ca?a": "caça", "m?es": "mães", "pe?o": "peço", "p?es": "pães", "tr?s": "três", "ver?": "verá",
	"vov?": "vovó", "?gua": "água", "ca?am": "caçam", "ent?o": "então", "f?ria": "fúria", "m?dia": "mídia",
	"ter?o": "terão", "r?dio": "rádio", "sa?da": "saída", "s?ria": "séria", "s?rio": "sério", "t?nis": "tênis",
	"?guas": "águas", "?tica": "ética", "abra?o": "abraço", "cont?m": "contém", "d?vida": "dúvida",
	"f?rias": "férias", "in?cio": "início", "m?dica": "médica", "m?dico": "médico", "perd?o": "perdão",
	"sa?das": "saídas", "t?mida": "tímida", "t?mido": "tímido", "t?pico": "típico", "mant?m": "mantém",
	"obt?m": "obtém", "det?m": "detém", "ret?m": "retém", "l?bios": "lábios", "l?bio": "lábio", "c?nico": "cínico",
}

// letterRank orders accented letters by how common they are, today's spelling first
// (the word list still has pre-2009 forms like "vôo"), to pick among other fillings.
const letterRank = "ãçáéíóúêâõôàü"

var (
	repairOnce sync.Once
	repairIdx  map[string]string // damaged shape ("trai??o") → word ("traição")
)

func shape(w string) string {
	var b strings.Builder
	for _, r := range w {
		if r > unicode.MaxASCII {
			b.WriteByte('?')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func rank(w string) int {
	n := 0
	rs := []rune(w)
	for i, r := range rs {
		if r > unicode.MaxASCII {
			if k := strings.IndexRune(letterRank, r); k >= 0 {
				n += k
			} else {
				n += len(letterRank)
			}
			if r == 'ã' && string(rs[i+1:]) == "es" {
				n += len(letterRank) // plurals in -ões are far more common than in -ães
			}
		}
	}
	return n
}

func loadRepair() {
	repairIdx = map[string]string{}
	zr, err := gzip.NewReader(bytes.NewReader(ptWordsGz))
	if err != nil {
		return // no word list: Repair changes nothing
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		w := sc.Text()
		k := shape(w)
		if old, ok := repairIdx[k]; !ok || rank(w) < rank(old) || (rank(w) == rank(old) && w < old) {
			repairIdx[k] = w
		}
	}
	if sc.Err() != nil {
		repairIdx = map[string]string{} // a damaged list: better nothing than half
		return
	}
	maps.Copy(repairIdx, preferred)
}

// A lone "?" between words was "é" or "à": "é" after a subject (ele é, essa é, a name),
// before a participle (é forçada) or anything else; "à" before a feminine word (à praia,
// à influência, à escravidão) or a word of the usual "à" phrases (à noite, à frente).
var aSubject = map[string]bool{"ele": true, "ela": true, "eles": true, "elas": true, "que": true, "isso": true,
	"isto": true, "aquilo": true, "tudo": true, "quem": true, "não": true, "n?o": true, "também": true, "tamb?m": true,
	"você": true, "voc?": true, "nunca": true, "sempre": true, "onde": true, "qual": true, "o": true, "a": true,
	"esse": true, "essa": true, "este": true, "esta": true, "aquele": true, "aquela": true, "ninguém": true,
	"ningu?m": true, "alguém": true, "algu?m": true}
var notFeminine = map[string]bool{"uma": true, "a": true, "esta": true, "essa": true, "toda": true, "outra": true,
	"mesma": true, "pouca": true, "muita": true, "hora": true}
var aWords = map[string]bool{"noite": true, "tarde": true, "frente": true, "morte": true, "mercê": true, "merc?": true,
	"luz": true, "cidade": true, "sorte": true, "parte": true, "mão": true, "m?o": true, "vontade": true, "margem": true}

func loneMark(at around) string {
	switch {
	case at.after == "":
		return "?"
	case at.dash || (at.after == "e" && !at.starts):
		return "–" // a lost dash: "anual – e mortal –"
	case at.starts:
		return "É"
	case at.before == "":
		return "é" // after a comma, a dash…
	case aSubject[strings.ToLower(at.before)] || unicode.IsUpper([]rune(at.before)[0]):
		return "é"
	}
	a := strings.ToLower(at.after)
	switch {
	case notFeminine[a] || hasAnySuffix(a, "ada", "ida", "adas", "idas"):
		return "é"
	case aWords[a] || hasAnySuffix(a, "a", "as", "ção", "são", "dão", "??o", "s?o", "d?o"):
		return "à"
	}
	return "é"
}

func hasAnySuffix(s string, suffixes ...string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

// around is what surrounds a word: the words next to it past one space ("" when
// punctuation or nothing is there), whether a sentence starts before it, and whether
// what follows it ends one.
type around struct {
	before, after string
	starts, ends  bool
	dash          bool // a lost dash opened earlier in the sentence: the next lone "?" closes it
}

// Repair gives the accented letters back to a text the guide sent with "?" in their
// place, word by word: a word made of letters and "?" takes the word list's word of
// that shape (keeping its capitals); unknown ones ending in "??o" / "??es" become
// "ção" / "ções"; a lone "?" between two words is "é" or "à". A question mark that
// ends a sentence, and text without "?", stay as they are.
func Repair(s string) string {
	if !strings.Contains(s, "?") {
		return s
	}
	repairOnce.Do(loadRepair)
	rs := []rune(s)
	var b strings.Builder
	dash := false
	for i := 0; i < len(rs); {
		if !isWordRune(rs[i]) {
			if strings.ContainsRune(".!;:", rs[i]) {
				dash = false // a dash does not outlive its sentence
			}
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i
		for j < len(rs) && isWordRune(rs[j]) {
			j++
		}
		at := around{before: wordBefore(rs, i), after: wordAfter(rs, j), starts: startsSentence(rs, i),
			ends: endsSentence(rs, j), dash: dash}
		w := repairWord(string(rs[i:j]), at)
		if w == "–" {
			dash = !dash
		}
		b.WriteString(w)
		i = j
	}
	return b.String()
}

func isWordRune(r rune) bool { return r == '?' || unicode.IsLetter(r) }

// repairWord repairs one word. When what follows ends a sentence, one "?" closing an
// otherwise whole lowercase word is a real question mark ("pertencer?"), not a lost
// letter ("pertencerá"); capitalised words are names more often than a question's last
// word ("Jos? Wilker"), so they are repaired.
func repairWord(tok string, at around) string {
	if !strings.Contains(tok, "?") {
		return tok
	}
	if at.ends && len(tok) > 1 && strings.HasSuffix(tok, "?") && !strings.Contains(tok[:len(tok)-1], "?") &&
		!unicode.IsUpper([]rune(tok)[0]) {
		return tok
	}
	if strings.Trim(tok, "?") == "" {
		if tok != "?" {
			return tok
		}
		return loneMark(at)
	}
	for _, r := range tok {
		if r > unicode.MaxASCII {
			return tok // real accents next to "?": not the guide's damage
		}
	}
	low := strings.ToLower(tok)
	w, ok := repairIdx[low]
	if !ok && strings.HasSuffix(low, "?") && strings.Contains(low[:len(low)-1], "?") {
		// A damaged word ending a question ("voc??"): the word, then its question mark.
		if fixed := repairWord(tok[:len(tok)-1], around{before: at.before}); fixed != tok[:len(tok)-1] {
			return fixed + "?"
		}
	}
	if !ok {
		stem := strings.TrimRight(low, "?")
		switch {
		case strings.HasSuffix(low, "??o") && !strings.Contains(low[:len(low)-3], "?"):
			w, ok = low[:len(low)-3]+"ção", true
		case strings.HasSuffix(low, "??es") && !strings.Contains(low[:len(low)-4], "?"):
			w, ok = low[:len(low)-4]+"ções", true
		case stem != low && !strings.Contains(stem, "?"):
			return tok // a word followed by a real question mark
		}
	}
	if !ok {
		return tok
	}
	return withCase(tok, w)
}

// withCase writes w with tok's capitals: all of them, the first, or none.
func withCase(tok, w string) string {
	letters, upper := 0, 0
	for _, r := range tok {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	switch {
	case letters > 1 && upper == letters:
		return strings.ToUpper(w)
	case upper > 0 && unicode.IsUpper([]rune(tok)[0]):
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		return string(r)
	}
	return w
}

// endsSentence: what follows position j ends a sentence: nothing, a closing quote or
// bracket, or a space before anything but a lowercase word (a lost letter is followed
// by the sentence going on, or by , . ; :).
func endsSentence(rs []rune, j int) bool {
	if j >= len(rs) {
		return true
	}
	switch rs[j] {
	case '"', '\'', ')', '»', '”':
		return true
	case ' ':
		// A lowercase word, or a lone "?" (a lost "é"/"à"), goes on with the sentence.
		return j+1 >= len(rs) || !(unicode.IsLower(rs[j+1]) || rs[j+1] == '?')
	}
	return false
}

// startsSentence: before position i there is only the start, or a full stop, an
// exclamation, a colon or the "||" the fields are kept apart by.
func startsSentence(rs []rune, i int) bool {
	k := i - 1
	for k >= 0 && rs[k] == ' ' {
		k--
	}
	return k < 0 || strings.ContainsRune(".!:|", rs[k])
}

// wordBefore / wordAfter: the word next to position i, past one space ("" when there
// is none: punctuation, the start or the end).
func wordBefore(rs []rune, i int) string {
	if i < 2 || rs[i-1] != ' ' {
		return ""
	}
	j := i - 1
	for j > 0 && isWordRune(rs[j-1]) {
		j--
	}
	return string(rs[j : i-1])
}

func wordAfter(rs []rune, j int) string {
	if j+1 >= len(rs) || rs[j] != ' ' {
		return ""
	}
	k := j + 1
	for k < len(rs) && (isWordRune(rs[k]) || unicode.IsDigit(rs[k])) {
		k++
	}
	return string(rs[j+1 : k])
}

// repairedFields are the details' texts Repair runs on (not addresses).
var repairedFields = []string{"synopsis", "genre", "cast", "director"}

// RepairMap repairs a details answer's texts in place.
func RepairMap(d map[string]any) {
	for _, k := range repairedFields {
		if s, ok := d[k].(string); ok {
			d[k] = Repair(s)
		}
	}
}
