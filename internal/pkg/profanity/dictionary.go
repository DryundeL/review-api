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

	`^(?:а|о|на|по|за|до|ни|не|вы|от|при|про|рас|под|недо)?ху(?:[йяю]|е(?:$|в|т|с|п|м|н|ш|ч|л|г|д|и|б))`,
	`^схуя`, `^[ао]хуит`, `^(?:до|по)хуи`, `^хуи(?:$|л|щ|н[аяюе])`, `^хул[ие]$`, `^(?:на|ни|до)хера$`,

	`^(?:на|по|за|до|от|вы|у|о|об|при|про|пере|раз|не|ни|недо|долбо|долба|мозго|мудо|зло|осто|насто)?` +
		`еб(?:$|а|у$|ут|уч|ущ|ун|л|и$|ис|ит|ил|ич|ищ|ы|ет|еш|ем|ей|ен[аеиьяю]|н[уеиы]|ш|ош|ок|ст|ся$|тв|ц[аоу]|к[аиоу])`,
	`ъеб`, `^(?:с|в|об|раз|под|взь)ьеб`,
	`^(?:на|за|по|до|ви|про|при|роз|вид|пид|довбо)?йоб(?:$|[анун])`,
	`^(?:на|за|по|до|ви|про|при|роз|вид|пид)?їб[анулие]`,

	`^бля$`, `бляд`, `^блят`, `^блеать$`, `^сукабля`,
	`^муда[кчц]`, `^муди[лш]`, `^мудо(?:$|з|х)`,
	`^сук(?:а|и|е|у|ой|ам|ами|ах|ин)$`, `^сучк(?:а|и|е|у|ой|ам|ами)$`, `^сучар`,
	// "під" is a common Ukrainian prefix, so the endings are listed
	`^пид[оа]р(?:$|а$|ы$|и$|у$|ом$|ов$|ам$|ами$|ас|ск|ок$|юг)`, `^пидр(?:$|а$|у$|ы$)`,
	`^г[ао]ндон`, `^шлю[хш]`, `^залуп(?:а|ы|у|е|ой)$`, `^манд(?:а|ы|у|ой)$`,
}

var latin = []string{
	// English
	`fuck`, `^fck(?:ing|in|ed)$`,
	`^(?:bull|horse|bat|ape|dog|dip|holy)?shit(?:s|ty|tier|tiest|ting|hole|holes|show|shows|head|heads|face|storm|post|posts|posting|less|load|loads|bag|bags)?$`,
	`^(?:ass|arse)holes?$`, `^bitch(?:$|es$|y$|in$|ing$)`, `^cunt(?:s|y)?$`, `^cocksuck`,
	// Russian in Latin letters
	`^(?:huinya|huynya|hujnya|hujnja|nahui|nahuy|nahuj|pohuy|pohuj|ohuen|ahuen|pizd|blyat|blyad|zaeb)`, `^blya$`,
	// Spanish and Portuguese
	`^mierdas?$`, `^gilipoll`, `^put[ao]s?$`, `^coño$`, `^joder$`, `^cabr[oó]n`,
	`^caralh`, `^fod(?:a|e|er|ase|ido|ida)$`, `^bostas?$`,
	// French
	`^merd(?:e|es|a|ique)$`, `^putains?$`, `^connards?$`, `^connasses?$`, `^foutre$`, `^encul(?:e|er|es|é|és|ée|ées)$`, `^niquer$`,
	// German
	`schei(?:ss|ß)`, `^arschl`, `^verfick`, `^ficken$`, `^hurens`, `^beschi(?:ss|ß)`, `^fotze`,
	// Italian
	`^vaffan`, `^cazz(?:o|i|ata|ate|one|uto)$`, `^stronz(?:o|a|i|e|ata|ate)$`, `^puttan(?:a|e|ata|ate|iere)$`,
	// Polish
	`^kurw(?:$|a|y|ę|ą|o$|i|sk)`, `^g[oó]wn[oa]$`, `^chuj`,
	`^(?:po|za|wy|u|od|roz|prze|do)?jeb(?:ać|ac$|ał|an[yaei]|n[ąi]|ie|ią)`, `^zajebi[sś]`, `^(?:s|wy|o|za|u|na)?pierd(?:ol|al|ziel)`,
	// Turkish; "amina" and "sıktı" with other vowels are a name and an ordinary verb
	`^sikti[rğ]`, `^amına$`, `^orospu`, `^yarra[kğ]`,
}

// phrases are obscene only as a whole: their words alone are names or ordinary words.
var phrases = []string{
	"какого хера", "на хера", "до хера", "ни хера",
	"fick dich", "nique ta", "nique sa",
}

// fragments are searched inside of the text: these languages have no spaces or glue endings to a word.
// Shorter ones, such as 他妈, 操你, クソ or 시발, are parts of ordinary words and names.
var fragments = []string{
	"真他妈", "他妈的", "操你妈", "傻逼",
	"くそったれ", "クソ映画", "クソが",
	"씨발", "개새끼", "좆",
}

// koreanStarts are obscene only at the start of a word: 생존나이프 is a survival knife.
var koreanStarts = []string{"병신", "존나"}

// exceptions are clean words and phrases that match a pattern, in the same form as words are compared.
var exceptions = []string{
	"сучка на дереве", "сучки на дереве", "без сучка", "на суку", "суки уотерхаус",
	"сука любовь", // the film Amores perros
}

// masks lists what may stand in place of a letter. There is no "#" for "е": it glues hashtags.
var masks = map[rune]string{
	'а': "@*#", 'е': "3*", 'и': "1*#", 'о': "0*#", 'у': "*#", 'ы': "*#", 'э': "*#", 'ю': "*#", 'я': "@*#",
	'б': "6", 'з': "3", 'ч': "4",
	'a': "@4*#", 'e': "3*#", 'i': "1*#", 'o': "0*#", 'u': "v*#", 's': "5$",
}

var (
	cyrillicRE        = compile(cyrillic)
	latinRE           = compile(latin)
	phrasesByFirst    = indexPhrases(phrases)
	exceptionsByFirst = indexPhrases(exceptions)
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

func indexPhrases(phrases []string) map[string][][]string {
	index := make(map[string][][]string, len(phrases))
	for _, phrase := range phrases {
		words := strings.Fields(phrase)
		index[words[0]] = append(index[words[0]], words)
	}
	return index
}
