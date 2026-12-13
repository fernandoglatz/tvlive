package vodinfo

import "testing"

func TestRepairPutsBackTheLettersTheGuideLost(t *testing.T) {
	cases := []struct{ in, want, why string }{
		{"O ex-policial Brian comete uma grande trai??o, juntando-se a um amigo ex-presidi?rio.",
			"O ex-policial Brian comete uma grande traição, juntando-se a um amigo ex-presidiário.", "a word per run of ?"},
		{"A??O, ANIMA??O, FIC??O CIENT?FICA, COM?DIA, MIST?RIO, DOCUMENT?RIO",
			"AÇÃO, ANIMAÇÃO, FICÇÃO CIENTÍFICA, COMÉDIA, MISTÉRIO, DOCUMENTÁRIO", "genres, in capitals"},
		{"Com?dia de ver?o", "Comédia de verão", "a capital first letter stays"},
		{"Por?m, ele se v? arrastado para o fim do ver?o.", "Porém, ele se vê arrastado para o fim do verão.", "short words by preference"},
		{"Ela s? quer o que s?o tr?s at? l?.", "Ela só quer o que são três até lá.", "the common short words"},
		{"Um homem retorna ? praia onde passava a inf?ncia.", "Um homem retorna à praia onde passava a infância.", "a lone ? before a feminine word: à"},
		{"Ele ? um homem que ? capaz de tudo.", "Ele é um homem que é capaz de tudo.", "a lone ? after a subject: é"},
		{"Ser? ela capaz de cruzar o seu caminho?", "Será ela capaz de cruzar o seu caminho?", "a real question mark stays"},
		{"Quem ? voc??", "Quem é você?", "a damaged word ending a question"},
		{"quem tem o direito de pertencer?", "quem tem o direito de pertencer?", "a question at the end: not a future tense"},
		{"Vai pertencer? Ninguém sabe.", "Vai pertencer? Ninguém sabe.", "a question before a new sentence"},
		{"Ele ser? morto, ou ser?, sim.", "Ele será morto, ou será, sim.", "mid-sentence it is the damage"},
		{"Com Jos? Wilker e Jo?o", "Com José Wilker e João", "names, even before a capital or at the end"},
		{`Ele perguntou: "quem vai pertencer?" e saiu.`, `Ele perguntou: "quem vai pertencer?" e saiu.`, "a question in quotes"},
		{"uma pintora desempregada, ? contratada para", "uma pintora desempregada, é contratada para", "a lone ? after a comma"},
		{"Sem rima. ? l? que tudo come?a.", "Sem rima. É lá que tudo começa.", "a lone ? starting a sentence"},
		{"Matt Murdock ? cego, mas Didi ? funcion?rio.", "Matt Murdock é cego, mas Didi é funcionário.", "after a name: é"},
		{"gra?as ? influ?ncia de um trabalho an?logo ? escravid?o.", "graças à influência de um trabalho análogo à escravidão.",
			"before a damaged feminine word: à"},
		{"cada um ? sua maneira, a verdade vem ? tona ? noite.", "cada um à sua maneira, a verdade vem à tona à noite.", "à phrases"},
		{"Na Calif?rnia j? ? dif?cil; a escola est? ? beira do fim.", "Na Califórnia já é difícil; a escola está à beira do fim.",
			"a damaged word before a lone ?"},
		{"Os cirurgi?es e os Guardi?es", "Os cirurgiões e os Guardiães", "-ões before -ães, when the list has both"},
		{"um evento anual ? e mortal ? entre os jovens", "um evento anual – e mortal – entre os jovens", "a lost dash"},
		{"provar que ? 100% Lobo", "provar que é 100% Lobo", "before a number"},
		{"mata Wayne, ? hora do fim; ela ? for?ada a fugir; essa ? a hist?ria.",
			"mata Wayne, é hora do fim; ela é forçada a fugir; essa é a história.", "é hora, é forçada, essa é"},
		{"Quem é você? Ninguém sabe.", "Quem é você? Ninguém sabe.", "proper text is left alone"},
		{"Ele grita ?", "Ele grita ?", "a lone ? with no word after it stays"},
		{"A xyzab??o e as xyzab??es", "A xyzabção e as xyzabções", "unknown words ending in ??o / ??es"},
		{"O que ?zrqx?", "O que ?zrqx?", "an unknown word stays as it is"},
		{"", "", "empty"},
	}
	for _, c := range cases {
		if got := Repair(c.in); got != c.want {
			t.Errorf("%s:\n Repair(%q)\n  = %q\n want %q", c.why, c.in, got, c.want)
		}
	}
}

func TestRepairFixesEveryTextFieldOfADetailsMap(t *testing.T) {
	d := map[string]any{"synopsis": "Uma trai??o.", "genre": "A??O", "cast": "Jos? Wilker", "director": "Jo?o",
		"url": "https://guide/movie/x?id=1", "image": "http://img/?a=1", "found": true}
	RepairMap(d)
	want := map[string]any{"synopsis": "Uma traição.", "genre": "AÇÃO", "cast": "José Wilker", "director": "João",
		"url": "https://guide/movie/x?id=1", "image": "http://img/?a=1", "found": true}
	for k, v := range want {
		if d[k] != v {
			t.Errorf("%s = %v, want %v", k, d[k], v)
		}
	}
}
