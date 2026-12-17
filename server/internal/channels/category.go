package channels

import (
	"regexp"
	"sort"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

// Smart groups (a playlist's flag): the playlist splits a category by brand (sports in
// ESPN, SporTV, Premiere, DAZN…; open TV in Abertos, Globo Sul, Record, SBT…), so its
// channels are regrouped by what they are, for the TVs only (the admin pages keep the
// playlist's groups).

// CategoryOrder is the order the categories come in on the TVs.
var CategoryOrder = []string{"Abertos", "Esportes", "Notícias", "Filmes e Séries", "24 horas", "Infantil", "Documentários",
	"Música", "Variedades", "Religiosos", "Legendados"}

type categoryRule struct {
	category string
	re       *regexp.Regexp
}

// words matches any of ws as whole words of a folded text.
func words(ws ...string) *regexp.Regexp {
	q := make([]string, len(ws))
	for i, w := range ws {
		q[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(^|[^a-z0-9])(` + strings.Join(q, "|") + `)([^a-z0-9]|$)`)
}

// The rules, first match wins, over the folded group (its last " | " part) and then the
// folded channel name. Order matters: "Series [24H]" is 24 horas before Filmes e Séries,
// "Kids [24H]" Infantil before 24 horas.
var categoryRules = []categoryRule{
	{"Infantil", words("kids", "infantil", "infantis", "cartoon", "cartoonito", "nick", "nickelodeon", "nick jr", "gloob", "gloobinho",
		"discovery kids", "disney junior", "disney channel", "baby", "tooncast", "boomerang", "zoomoo")},
	{"Música", words("musica", "musicas", "music", "mtv", "multishow music", "bis", "vh1", "trace", "art & music", "radio")},
	{"24 horas", words("24h", "24 horas", "series 24h")},
	{"Esportes", words("esporte", "esportes", "sport", "sports", "espn", "sportv", "premiere", "dazn", "nba", "mls", "nfl", "formula 1",
		"f1", "goat", "sportynet", "copinha", "copinhas", "estaduais", "jogos", "eventos", "combate", "ufc", "band sports",
		"bandsports", "tnt sports", "xsports", "canal do inter", "fifa", "paulistao", "brasileirao", "libertadores", "cazetv",
		"caze tv", "nosso futebol", "futebol", "racing", "golf", "tennis")},
	{"Notícias", words("noticia", "noticias", "news", "cnn", "globonews", "globo news", "bandnews", "band news", "jovem pan news",
		"record news", "cnbc", "bbc news", "sky news", "euronews", "tv senado", "tv camara", "tv justica")},
	{"Documentários", words("documentario", "documentarios", "discovery", "history", "history 2", "h2", "nat geo", "national geographic",
		"animal planet", "investigation discovery", "id", "curiosity", "smithsonian")},
	{"Filmes e Séries", words("filmes", "series", "filme", "hbo", "telecine", "disney plus", "disney+", "paramount", "paramount +",
		"amazon prime video", "prime video", "apple tv", "netflix", "star+", "star plus", "megapix", "warner", "tnt", "tnt series",
		"space", "universal", "axn", "sony", "amc", "cinemax", "fx", "studio universal", "canal brasil", "max", "film", "movies",
		"cine", "cinema")},
	{"Abertos", words("abertos", "aberto", "globo", "record", "sbt", "band", "redetv", "rede tv", "cultura", "tv brasil", "rede vida",
		"tv aparecida", "gazeta")},
	{"Variedades", words("variedades", "fazenda", "a fazenda", "bbb", "big brother", "gnt", "multishow", "viva", "e!", "tlc",
		"discovery home & health", "home & health", "food network", "hgtv", "lifetime", "comedy central", "reality")},
	{"Religiosos", words("religiosos", "religioso", "gospel", "cancao nova", "aparecida", "rede seculo 21", "evangelizar", "novo tempo")},
	{"Legendados", words("legendados", "legendado")},
}

// Country groups keep their channels: name rules would flood Esportes with hundreds of
// foreign sports channels.
var countryGroups = words("estados unidos", "eua", "usa", "alemanha", "turquia", "franca", "reino unido", "uk", "canada", "espanha",
	"italia", "portugal", "argentina", "africa do sul", "bolivia", "australia", "israel", "mexico", "chile", "colombia", "peru",
	"uruguai", "paraguai", "india", "arabia", "arabe", "russia", "polonia", "holanda", "belgica", "suica", "austria", "grecia",
	"latinos", "latino", "internacional", "internacionais")

// guideCategories maps the guide's programme categories (XMLTV <category>, folded) to ours.
var guideCategories = map[string]string{
	"desenho": "Infantil", "infantil": "Infantil", "animacao": "Infantil", "children": "Infantil", "kids": "Infantil",
	"documentario": "Documentários", "investigacao": "Documentários", "viagem": "Documentários", "educativo": "Documentários",
	"documentary": "Documentários", "natureza": "Documentários", "nature": "Documentários",
	"informativo": "Notícias", "politica": "Notícias", "entrevista": "Notícias", "news": "Notícias", "jornalismo": "Notícias",
	"telejornal": "Notícias",
	"esportivo":  "Esportes", "esporte": "Esportes", "esportes": "Esportes", "sports": "Esportes", "sport": "Esportes",
	"futebol": "Esportes",
	"musical": "Música", "music": "Música", "musica": "Música",
	"religiao": "Religiosos", "religioso": "Religiosos", "religion": "Religiosos",
	"acao": "Filmes e Séries", "drama": "Filmes e Séries", "policial": "Filmes e Séries", "comedia": "Filmes e Séries",
	"movie": "Filmes e Séries", "filme": "Filmes e Séries", "series": "Filmes e Séries", "serie": "Filmes e Séries",
	"aventura": "Filmes e Séries", "romance": "Filmes e Séries", "fantasy": "Filmes e Séries", "sitcom": "Filmes e Séries",
	"comedy": "Filmes e Séries", "action": "Filmes e Séries", "adventure": "Filmes e Séries", "suspense": "Filmes e Séries",
	"terror": "Filmes e Séries", "thriller": "Filmes e Séries", "ficcao": "Filmes e Séries",
	"reality show": "Variedades", "variety": "Variedades", "show": "Variedades", "talk show": "Variedades",
	"culinaria": "Variedades", "estilo de vida": "Variedades",
}

// lastPart is a playlist group's own name: "Canais | ESPN" → "ESPN".
func lastPart(group string) string {
	parts := strings.Split(group, "|")
	return strings.TrimSpace(parts[len(parts)-1])
}

func ruleFor(text string) string {
	for _, r := range categoryRules {
		if r.re.MatchString(text) {
			return r.category
		}
	}
	return ""
}

// Category is what a channel is, from its playlist group, else its name, else the most
// frequent of its guide programmes' categories (guide: category → programmes; nil: none);
// "" when nothing says, or when its group is a country's (it keeps it).
func Category(group, name string, guide map[string]int) string {
	cat, open := groupCategory(group)
	if cat != "" || !open {
		return cat
	}
	return nameCategory(name, guide)
}

// groupCategory is what a playlist group says: its category, or open (true) when the
// group says nothing and its channels' names (or guide) may (a country's group: never).
func groupCategory(group string) (cat string, open bool) {
	g := fold(lastPart(group))
	if countryGroups.MatchString(g) {
		return "", false
	}
	if c := ruleFor(g); c != "" {
		return c, false
	}
	return "", true
}

// nameCategory is what a channel's name says, else its guide programmes ("" when nothing).
func nameCategory(name string, guide map[string]int) string {
	if c := ruleFor(fold(name)); c != "" {
		return c
	}
	counts := map[string]int{}
	for cat, n := range guide {
		if c := guideCategories[fold(cat)]; c != "" {
			counts[c] += n
		}
	}
	best, most := "", 0
	for _, c := range CategoryOrder { // ties: the first in the order, so the answer never varies
		if counts[c] > most {
			best, most = c, counts[c]
		}
	}
	return best
}

// SmartGroups regroups the channels of the playlists smart says (radios, cameras and
// channels the admin regrouped by hand left alone) by Category, guide giving a channel's
// guide categories (nil: no guide). The categories come in CategoryOrder where the first
// regrouped channel was; every other channel keeps its place. Inside a category, the
// channels known says the guide has come first, then by name as people read it (quality
// tags aside: SPORTV before SPORTV 2); known nil: none. chs is not changed.
func SmartGroups(chs []store.Channel, smart func(store.Channel) bool, guide func(store.Channel) map[string]int,
	known func(store.Channel) bool) []store.Channel {
	type verdict struct {
		cat         string
		open, radio bool
	}
	groups := map[string]verdict{}   // each group's own verdict, worked out once (~60 groups, ~8,000 channels)
	cats := make([]string, len(chs)) // the category of each channel ("": it stays as it is)
	byCat := map[string][]int{}      // category → the channels in it (indices: channels are large to copy)
	rest := make([]int, 0, len(chs))
	at := -1 // where the categories go: among rest, before this many channels
	for i, c := range chs {
		cat := ""
		if c.Kind == "stream" && c.CustomGroup == "" && smart(c) {
			v, ok := groups[c.Group]
			if !ok {
				v.radio = IsRadio(c) // a stream's being a radio depends on its group only
				v.cat, v.open = groupCategory(c.Group)
				groups[c.Group] = v
			}
			if !v.radio {
				cat = v.cat
			}
			if cat == "" && v.open && !v.radio {
				var gc map[string]int
				if guide != nil {
					gc = guide(c)
				}
				cat = nameCategory(c.Name, gc)
			}
		}
		if cat == "" {
			rest = append(rest, i)
			continue
		}
		if at < 0 {
			at = len(rest)
		}
		cats[i] = cat
		byCat[cat] = append(byCat[cat], i)
	}
	if at < 0 {
		return chs
	}
	out := make([]store.Channel, 0, len(chs))
	add := func(i int) {
		c := chs[i]
		if cats[i] != "" {
			c.Group = cats[i]
		}
		out = append(out, c)
	}
	for _, i := range rest[:at] {
		add(i)
	}
	for _, cat := range CategoryOrder {
		for _, i := range inOrder(chs, byCat[cat], known) {
			add(i)
		}
	}
	for _, i := range rest[at:] {
		add(i)
	}
	return out
}

// inOrder sorts a category's channels (indices into chs): the ones the guide knows first,
// then by their name on the TVs; ties keep the playlist's order.
func inOrder(chs []store.Channel, idx []int, known func(store.Channel) bool) []int {
	type key struct {
		i     int
		known bool
		name  string
	}
	keys := make([]key, len(idx))
	for n, i := range idx {
		keys[n] = key{i: i, known: known != nil && known(chs[i]), name: DisplayName(chs[i])}
	}
	sort.SliceStable(keys, func(a, b int) bool {
		if keys[a].known != keys[b].known {
			return keys[a].known
		}
		return NameLess(keys[a].name, keys[b].name)
	})
	out := make([]int, len(keys))
	for n, k := range keys {
		out[n] = k.i
	}
	return out
}
