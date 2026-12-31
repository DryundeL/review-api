package profanity

import (
	"regexp"
	"strings"
)

// Patterns are compared with one lower-case word where "ё" and "є" are "е" and "і" is "и".
// They may hold only letters, ^ $ | ( ) ? : and [...] without ranges: widen changes their letters.
// Short roots are anchored and list what may follow, because ordinary words contain them.
var cyrillic = []string{
	`пизд`, `пезд[аеоуы]`,

	`^(?:а|о|на|по|за|до|ни|не|вы|от|при|про|рас|под|недо)?ху[йяюе]`,
	`^[ао]хуит`, `^(?:до|по)хуи`, `^хуи(?:$|л|н|щ)`, `^хули$`,
	`^(?:на|ни|до)?хера$`,

	`^(?:на|по|за|до|от|вы|у|о|об|при|про|пере|раз|не|ни|недо|долбо|долба|мозго|мудо)?` +
		`еб(?:$|а|у$|ут|уч|ущ|ун|л|и$|ис|ит|ил|ич|ищ|ы|ет|еш|ем|ен|ей|н|ш|ош|ок|с|т|ц|к)`,
	`[ъь]еб[аеиуылнош]`,
	`^(?:на|за|по|до|ви|про|при|роз|вид|пид|довбо)?йоб`,
	`^(?:на|за|по|до|ви|про|при|роз|вид|пид)?їб[анулие]`,

	`^бля$`, `бляд`, `^блят`, `^блеать$`,
	`^муда[кчц]`, `^муди[лш]`, `^мудо(?:$|з|х)`,
	`^сук(?:а|и|е|у|ой|ам|ами|ах|ин)$`, `^сучк(?:а|и|е|у|ой|ам|ами)$`, `^сучар`,
	`^г[ао]ндон`, `^пид[оа]р`, `^пидр(?:$|а|у|ы|и)`, `^шлю[хш]`, `^залуп`, `^манд(?:а|ы|у|ой)$`,
}

var latin = []string{
	// English
	`fuck`, `^fck`,
	`^(?:bull|horse|bat|ape|dog|dip|holy)?shit(?:s|ty|tier|tiest|ting|hole|holes|show|shows|head|heads|face|storm|post|posts|posting|less|load|loads|bag|bags)?$`,
	`^(?:ass|arse)holes?$`, `^bitch(?:$|es$|y$|in$|ing$)`, `^cunt(?:s|y)?$`, `^cocksuck`,
	// Russian in Latin letters
	`^(?:huinya|huynya|hujnya|hujnja|nahui|nahuy|nahuj|pohuy|pohuj|ohuen|ahuen|pizd|blyat|blyad|zaeb)`, `^blya$`,
	// Spanish and Portuguese
	`^mierdas?$`, `^gilipoll`, `^put[ao]s?$`, `^coño$`, `^joder$`, `^cabr[oó]n`,
	`^caralh`, `^fod(?:a|e|er|ase|ido|ida)$`, `^porra$`, `^bostas?$`,
	// French
	`^merd(?:e|es|a|ique)$`, `^putains?$`, `^connards?$`, `^connasses?$`, `^foutre$`, `^encul`, `^nique[rz]?$`,
	// German
	`schei(?:ss|ß)`, `^arschl`, `^verfick`, `^fick(?:$|en$|t$)`, `^hurens`, `^beschi(?:ss|ß)`, `^fotze`,
	// Italian
	`^vaffan`, `^cazz(?:o|i|ata|ate|one|uto)$`, `^stronz`, `^puttan`,
	// Polish
	`^kurw`, `^g[oó]wn[oa]$`, `^chuj`, `^(?:po|za|wy|u|od|roz|prze|do)?jeb(?:a|n|ie)`, `^(?:s|wy|o|za|u|na)?pierd(?:ol|al|ziel)`,
	// Turkish; "amina" with a dotted i is a name
	`^s[iı]kt[iı][rğ]`, `^amına$`, `^orospu`, `^yarra[kğ]`,
}

// fragments are searched inside of the text: these languages have no spaces or glue endings to a word.
// Shorter ones, such as 他妈, クソ or 시발, are parts of ordinary words.
var fragments = []string{
	"真他妈", "他妈的", "操你", "傻逼",
	"くそったれ", "クソ映画", "クソが",
	"씨발", "병신", "존나", "개새끼", "좆",
}

// exceptions are clean words and phrases that match a pattern, in the same form as words are compared.
var exceptions = []string{
	"сучка на дереве", "сучки на дереве", "без сучка", "на суку",
}

// masks lists what may stand in place of a letter.
var masks = map[rune]string{
	'а': "@*#", 'е': "3*#", 'и': "1*#", 'о': "0*#", 'у': "*#", 'ы': "*#", 'э': "*#", 'ю': "*#", 'я': "@*#",
	'б': "6", 'з': "3", 'ч': "4",
	'a': "@4*#", 'e': "3*#", 'i': "1*#", 'o': "0*#", 'u': "v*#", 's': "5$",
}

var (
	cyrillicRE        = compile(cyrillic)
	latinRE           = compile(latin)
	exceptionsByFirst = indexExceptions(exceptions)
)

// compile joins the patterns. Masks are part of the expression, so a word full of them
// does not have to be expanded into every reading.
func compile(patterns []string) *regexp.Regexp {
	widened := make([]string, len(patterns))
	for i, p := range patterns {
		widened[i] = widen(p)
	}
	return regexp.MustCompile(strings.Join(widened, "|"))
}

// widen lets every letter of a pattern match its masks too, inside and outside of [...].
func widen(pattern string) string {
	var out strings.Builder
	inClass := false
	for _, r := range pattern {
		switch {
		case r == '[' || r == ']':
			inClass = r == '['
			out.WriteRune(r)
		case masks[r] == "":
			out.WriteRune(r)
		case inClass:
			out.WriteString(string(r) + masks[r])
		default:
			out.WriteString("[" + string(r) + masks[r] + "]")
		}
	}
	return out.String()
}

func indexExceptions(phrases []string) map[string][][]string {
	index := make(map[string][][]string, len(phrases))
	for _, phrase := range phrases {
		words := strings.Fields(phrase)
		index[words[0]] = append(index[words[0]], words)
	}
	return index
}
