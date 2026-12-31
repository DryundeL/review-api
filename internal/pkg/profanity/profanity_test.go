package profanity

import (
	_ "embed"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/phrases.tsv
var phrasesFile string

// TestPhrases: "refuse" must be found and "pass" must not; "miss" is obscene but may slip through.
func TestPhrases(t *testing.T) {
	rows := strings.Split(strings.TrimSpace(phrasesFile), "\n")
	if len(rows) != 270 {
		t.Fatalf("phrases = %d, want 270", len(rows))
	}
	for _, row := range rows {
		parts := strings.Split(row, "\t")
		if len(parts) != 3 {
			t.Fatalf("broken row %q", row)
		}
		label, group, phrase := parts[0], parts[1], parts[2]
		word, found := Find(phrase)
		switch label {
		case "refuse":
			if !found {
				t.Errorf("%s: %q is not refused", group, phrase)
			}
		case "pass":
			if found {
				t.Errorf("%s: %q is refused for %q", group, phrase, word)
			}
		case "miss":
			if found {
				t.Logf("%s: %q is refused now, relabel it", group, phrase)
			}
		default:
			t.Errorf("unknown label %q", label)
		}
	}
}

func TestFindReturnsOriginalWord(t *testing.T) {
	long := "хуй" + strings.Repeat("я", 100) + "ня"
	for _, tc := range []struct{ text, word string }{
		{"Ну и ХУЙНЯ!", "ХУЙНЯ"},
		{"Это «пиздец», да", "пиздец"},
		{"Вот *хуйня* какая", "хуйня"},
		{"Просто х*йня", "х*йня"},
		{"Пи3дец, а не фильм", "Пи3дец"},
		{"ну п.и.з.д.е.ц полный", "п.и.з.д.е.ц"},
		{"о х у е н н о", "о х у е н н о"},
		{"хуууууйня", "хуууууйня"},
		{"\u0078\u0079йня", "\u0078\u0079йня"},
		{"ну ху\u200bйня", "ху\u200bйня"},
		{"f*ck this", "f*ck"},
		{"fvck this", "fvck"},
		{"sh1t", "sh1t"},
		{"a$$hole writer", "a$$hole"},
		{"这部电影真他妈垃圾", "真他妈"},
		{long, string([]rune(long)[:64])},
		{"какого" + strings.Repeat(" ", 100) + "хера", "какого" + strings.Repeat(" ", 58)},
	} {
		word, found := Find(tc.text)
		if !found || word != tc.word {
			t.Errorf("Find(%q) = %q, %v; want %q", tc.text, word, found, tc.word)
		}
	}
}

func TestCleanWords(t *testing.T) {
	const words = `застрахуй застрахуйте подстрахуй страхуем психует тихую плохую сухую глухую себе себя тебе
		небо хлеб хлебать требует потреблять употребил оскорбил колебался мебель стебель лебедь ребёнок дебют
		дебаты погреб гребля учёба рубль рублях грабли сабля дирижабль корабля бляшка блямба хулиган Хулио
		херувим Херсон хутор худой похудел художник команда мандарин мандат мудрый мудрец пиджак пицца Пизанская
		барсук засуха сукно скипидар ass dick Dickens class assassin cockpit Scunthorpe Fukuoka shiitake shitake
		他妈妈 他妈妈的书 タクソノミー 시발점 36кг 36см 36лет 3б Amina hui
		підручник підрахунок підрахував підрив підривник підрізати підріс підрівняти підорвав підорвали підорожчання
		ебенове ебеновий Пидорка Йобст Хера Хуерта Хуинь Тьебо ЕБС ЕБН залупить
		3балла 3баллов 3билета 3блока 3бутылки 5*баллов 5hit 5hits #роль#боевик #жесть#боль #на#баттл
		fick Fick FCK Jebaited Jebali puttanesca enculturation enculturate stronzio Kurwenal sıktığı sıktırdı
		porra Nique 曹操你好 体操你喜欢吗 질병신고 생존나이프 보존나무`
	for _, word := range strings.Fields(words) {
		if got, found := Find(word); found {
			t.Errorf("%q is refused for %q", word, got)
		}
	}
}

func TestObsceneWords(t *testing.T) {
	const words = `пидор пидоры пидорас пидарас пидорский підорас підари пидр йобаний довбойоб наебал заебись ебнул
		ебёна ебтвоюмать разъёб объёб подъёбка взъёбка разъебали съебался сьебался схуяли хуле остоебало настоебало
		злоебучий сукаблять нахера дохера нихера хуета хуёвый хуесос залупа fcking ficken puttana puttane enculé
		stronzo stronzi kurwa kurwy jebać jebany zajebisty siktir siktiğimin niquer 操你妈 병신`
	for _, word := range strings.Fields(words) {
		if got, found := Find(word); !found || got != word {
			t.Errorf("Find(%q) = %q, %v", word, got, found)
		}
	}
}

func TestPhraseMakesWordObscene(t *testing.T) {
	for text, want := range map[string]string{
		"Какого хера закрыли": "Какого хера",
		"а на хера это":       "на хера",
		"богиня Хера":         "",
		"Хера Хильмар":        "",
		"Fick dich":           "Fick dich",
		"Nathaniel Fick":      "",
		"Nique ta mère":       "Nique ta",
		"Суки Уотерхаус":      "",
		"вот суки":            "суки",
		"ну и х у й н я":      "х у й н я",
	} {
		if word, found := Find(text); word != want || found != (want != "") {
			t.Errorf("Find(%q) = %q, %v; want %q", text, word, found, want)
		}
	}
}

func TestExceptionCoversOnlyItsWord(t *testing.T) {
	for text, want := range map[string]string{
		"сучка на дереве":         "",
		"Сука любовь":             "",
		"фильм «Сука-любовь»!":    "",
		"Сука любовь, вот сука":   "сука",
		"любовь сука":             "сука",
		"сучка на дереве, хуйня":  "хуйня",
		"застрахуй эту хуйню":     "хуйню",
		"shitake and bullshit":    "bullshit",
		"сучка, хватит на дереве": "сучка",
	} {
		if word, found := Find(text); word != want || found != (want != "") {
			t.Errorf("Find(%q) = %q, %v; want %q", text, word, found, want)
		}
	}
}

func TestSpacedLettersNeedOneSeparator(t *testing.T) {
	for text, want := range map[string]bool{
		"х у й": true, "х.у.й": true, "х-у-й": true, "х_у_й": true,
		"х, у, й": false, "х,у,й": false, "х\nу\nй": false, "х  у  й": false,
	} {
		if _, found := Find(text); found != want {
			t.Errorf("Find(%q) = %v, want %v", text, found, want)
		}
	}
}

func TestWorstInputs(t *testing.T) {
	start := time.Now()
	for name, text := range map[string]string{
		"empty":          "",
		"masks":          strings.Repeat("*", 50000),
		"masked letters": strings.Repeat("х*", 25000),
		"single letters": strings.Repeat("а ", 25000),
		"invalid utf-8":  "\xff\xfeтекст",
	} {
		if word, found := Find(text); found {
			t.Errorf("%s: found %.40q", name, word)
		}
	}
	// loose on purpose: CI runs with the race detector
	if spent := time.Since(start); spent > 2*time.Second {
		t.Errorf("took %s", spent)
	}
}

func BenchmarkFind50k(b *testing.B) {
	const sentence = "Сюжет развивается медленно, но рисовка потрясающая, а герои живые и запоминаются надолго. "
	text := string([]rune(strings.Repeat(sentence, 700))[:50000])
	for b.Loop() {
		if word, found := Find(text); found {
			b.Fatalf("found %q", word)
		}
	}
}
