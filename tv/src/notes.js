/* What changed in each version of the TV app, for the people watching (Sobre shows the
   newest; a start on a new version says it was updated). Newest first; every entry has
   the same lines in Portuguese and English. Add an entry with every new version. ES5. */
(function (root) {
    'use strict';
    root.TvLive = root.TvLive || {};
    root.TvLive.Notes = [
        {
            version: '0.69.5', date: '2026-12-23',
            pt: ['Os avisos (azuis e vermelhos) aparecem no canto de baixo à direita, por cima de tudo, como uma notificação'],
            en: ['Messages (blue and red) show in the bottom-right corner, over everything, like a notification']
        },
        {
            version: '0.69.4', date: '2026-12-23',
            pt: ['Os cartões das câmeras mostram a imagem de agora, não a de horas atrás, ao abrir Câmeras'],
            en: ['Camera cards show the picture of now, not one from hours ago, when Câmeras opens']
        },
        {
            version: '0.69.3', date: '2026-12-23',
            pt: ['O cartão do Mosaico mostra as câmeras em vez de uma imagem preta'],
            en: ['The Mosaico card shows the cameras instead of a black picture']
        },
        {
            version: '0.69.2', date: '2026-12-23',
            pt: ['Os cartões das câmeras mostram sempre uma imagem da própria câmera, na hora, e nunca mais o logo de outro canal enquanto ela carrega'],
            en: ['Camera cards always show a picture from the camera itself, at once, and never another channel\'s logo while it loads']
        },
        {
            version: '0.69.1', date: '2026-12-23',
            pt: ['Canais ao vivo não mudam mais de velocidade sozinhos para alcançar o ao vivo (a imagem ia e voltava em algumas TVs Samsung); câmeras ainda alcançam, mas sem ficar alternando'],
            en: ['Live channels no longer change speed on their own to catch up with live (the picture ran back and forth on some Samsung TVs); cameras still catch up, without flipping back and forth']
        },
        {
            version: '0.69.0', date: '2026-12-23',
            pt: ['Nas TVs Android e no Fire TV, canais, câmeras, filmes e séries tocam no player do próprio aparelho: imagem lisa também em 4K, e voltar até 5 minutos num canal ao vivo'],
            en: ['On Android TVs and the Fire TV, channels, cameras, movies and series play in the device\'s own player: smooth pictures in 4K too, and up to 5 minutes of rewind on a live channel']
        },
        {
            version: '0.68.0', date: '2026-12-23',
            pt: ['tvlive também roda em TVs Android e no Fire TV Stick: na rede de casa fala direto com o servidor, fora dela usa o endereço público'],
            en: ['tvlive also runs on Android TVs and the Fire TV Stick: at home it talks to the server directly, away from home it uses the public address']
        },
        {
            version: '0.67.6', date: '2026-12-22',
            pt: ['Um trailer que o YouTube recusa por um instante é tentado de novo na hora, e não fica uma hora sem tocar'],
            en: ['A trailer YouTube refuses for a moment is tried again at once, instead of staying off for an hour']
        },
        {
            version: '0.67.5', date: '2026-12-22',
            pt: ['Filmes e séries que a sua lista não tem dizem onde assistir: em Filmes em alta, Séries em alta e na página do título aparecem os streamings (Netflix, Max…), os grátis e onde alugar ou comprar',
                'A busca também acha filmes e séries que a sua lista não tem, em fileiras próprias, com onde assistir'],
            en: ['Movies and series your playlist lacks say where to watch them: Trending movies, Trending series and the title\'s page show the streaming services (Netflix, Max…), the free ones and where to rent or buy',
                'Search also finds movies and series your playlist lacks, in rows of their own, with where to watch them']
        },
        {
            version: '0.67.4', date: '2026-12-21',
            pt: ['Voltar durante um filme vai direto para a página dele, sem mostrar o início antes',
                'Continuar assistindo mostra um filme uma vez só, mesmo quando mais de uma cópia dele foi assistida'],
            en: ['Back during a movie goes straight to its page, without showing the home first',
                'Continuar assistindo shows a movie once, even when more than one of its copies was watched']
        },
        {
            version: '0.67.3', date: '2026-12-21',
            pt: ['Canais, Filmes, Séries e Rádios começam com o seu Continuar assistindo e os seus Favoritos'],
            en: ['Canais, Filmes, Séries and Rádios start with their own Continuar assistindo and Favoritos']
        },
        {
            version: '0.67.2', date: '2026-12-21',
            pt: ['Um filme aparece uma vez só na busca e nas listas, mesmo com cópias enviadas em anos diferentes',
                'Edições como Preto e Branco aparecem com o nome da edição',
                'Na TV LG, um Voltar fecha o teclado e a busca; ↑ e ↓ também saem da caixa de busca'],
            en: ['A movie shows once in search and in the lists, even with copies uploaded in different years',
                'Editions such as Preto e Branco (black and white) show with the edition\'s name',
                'On the LG TV, one Back closes the keyboard and the search; ↑ and ↓ also leave the search box']
        },
        {
            version: '0.67.1', date: '2026-12-21',
            pt: ['Voltar durante um filme ou episódio volta para a página de onde ele começou, e dali cada Voltar refaz o caminho (o ator, a página anterior, o início)',
                'Os trailers voltaram a carregar, e os filmes usam primeiro os trailers dublados e legendados do canal Ingresso.com',
                'Em alta não mostra mais eventos que o TMDB lista como filmes, como a transmissão de uma estreia mundial',
                'Buscar no início mostra o que é digitado e encontra filmes, séries e atores, além de canais, rádios e câmeras'],
            en: ['Back during a movie or episode returns to the page it was started from, and from there each Back retraces the way (the actor, the page before, the home)',
                'Trailers load again, and movies use the dubbed and subtitled trailers of the Ingresso.com channel first',
                'Em alta no longer shows events TMDB lists as movies, such as a world premiere\'s broadcast',
                'Buscar on the home shows what is typed and finds movies, series and actors, besides channels, radios and cameras']
        },
        {
            version: '0.66.12', date: '2026-12-17',
            pt: ['O guia só troca o tvg-id de um canal pelo nome quando há com o que comparar'],
            en: ['The guide only swaps a channel\'s tvg-id for its name when there is something to compare']
        },
        {
            version: '0.66.11', date: '2026-12-17',
            pt: ['Voltar com a linha do tempo na tela só esconde a linha do tempo; o filme, episódio ou trailer continua'],
            en: ['Back with the timeline on screen only hides the timeline; the movie, episode or trailer goes on']
        },
        {
            version: '0.66.10', date: '2026-12-17',
            pt: ['Elenco tem o fundo da página do filme ou série: a imagem, ou o trailer que já toca no fundo, que continua ao voltar para a página',
                'Atores sem foto aparecem num círculo, sem o ícone de imagem quebrada'],
            en: ['Elenco has the movie or series page\'s background: its picture, or the trailer already playing behind it, which goes on back on the page',
                'Actors without a photo show a plain circle, without the broken-picture icon']
        },
        {
            version: '0.66.9', date: '2026-12-17',
            pt: ['Na página de um filme ou série, ↓ e ↑ passam para o botão da linha de baixo ou de cima'],
            en: ['On a movie or series page, ↓ and ↑ go to the button on the row below or above']
        },
        {
            version: '0.66.8', date: '2026-12-17',
            pt: ['O botão Trailer na página de um filme ou série continua o trailer que já toca no fundo, em tela cheia, sem voltar ao começo'],
            en: ['The Trailer button on a movie or series page goes on with the trailer already playing in the background, full screen, without starting over']
        },
        {
            version: '0.66.7', date: '2026-12-17',
            pt: ['Sair de um cartão que toca no fundo para outro canal, rádio ou filme volta a tocar o novo no fundo depois de 5 segundos',
                'As etiquetas EPG da lista antiga não aparecem mais por cima do canal que toca no fundo',
                'Um canal cuja lista aponta para o guia de outro (BAND NEWS com o da Record News) mostra o próprio guia'],
            en: ['Moving from a card playing in the background to another channel, radio or movie plays the new one in the background again after 5 seconds',
                'The old list\'s EPG tags no longer show over the channel playing in the background',
                'A channel whose playlist points at another channel\'s guide (BAND NEWS at Record News\') shows its own guide']
        },
        {
            version: '0.66.6', date: '2026-12-17',
            pt: ['Voltar de um canal, rádio ou câmera para o início continua tocando no fundo do seu cartão, até o cursor sair dele'],
            en: ['Back from a channel, radio or camera to the home keeps it playing behind its card, until the cursor leaves it']
        },
        {
            version: '0.66.5', date: '2026-12-17',
            pt: ['OK num canal, rádio ou câmera que já toca no fundo continua o mesmo stream, sem começar de novo'],
            en: ['OK on a channel, radio or camera already playing in the background goes on with the same stream, without starting again']
        },
        {
            version: '0.66.4', date: '2026-12-17',
            pt: ['Descer do menu para o filme, série ou canal em destaque não interrompe mais o trailer ou o canal que já toca no fundo'],
            en: ['Going down from the menu onto the highlighted movie, series or channel no longer stops the trailer or channel already playing in the background']
        },
        {
            version: '0.66.3', date: '2026-12-16',
            pt: ['A página de um filme ou série também toca o trailer no fundo depois de 5 segundos, se ele ainda não estiver tocando'],
            en: ['A movie or series page also plays its trailer in the background after 5 seconds, when it is not playing yet']
        },
        {
            version: '0.66.2', date: '2026-12-16',
            pt: ['O trailer no fundo começa depois de 5 segundos parado no título (antes, 3)',
                'OK no título com o trailer tocando abre a página dele com o trailer continuando por trás',
                'O trailer ou canal no fundo não fica mais escondido atrás da tela de Carregando'],
            en: ['The background trailer starts after resting 5 seconds on a title (was 3)',
                'OK on a title whose trailer plays opens its page with the trailer going on behind it',
                'The background trailer or channel is no longer hidden behind the Loading screen']
        },
        {
            version: '0.66.1', date: '2026-12-16',
            pt: ['Trailer e canal no fundo da tela inicial aparecem de verdade (antes só se ouvia o som, por trás da imagem do título)'],
            en: ['The trailer or channel behind the home now shows (before, only its sound came through, under the title\'s picture)']
        },
        {
            version: '0.66.0', date: '2026-12-16',
            pt: ['Parar alguns segundos num canal ou numa câmera da tela inicial mostra ao vivo no fundo, com som; numa rádio, toca o som',
                'O canal só toca no fundo quando a lista tem vaga livre, e sai sozinho quando outra TV precisa da vaga'],
            en: ['Resting a few seconds on a channel or a camera on the home shows it live in the background, with sound; on a radio, its sound plays',
                'A channel only plays in the background when the playlist has a free place, and steps aside by itself when another TV needs it']
        },
        {
            version: '0.65.1', date: '2026-12-16',
            pt: ['Novidades não repete mais um filme quando só uma das cópias teve os detalhes abertos',
                'No celular: arrastar o dedo rola a tela inicial e as páginas (para os lados e para cima e para baixo)',
                'No celular e no navegador: botão Voltar no canto de cima, fora da tela inicial',
                'Trailer no fundo: se um trailer não pode ser baixado, tenta o próximo do filme'],
            en: ['New no longer repeats a film when only one of its copies had its details opened',
                'On phones: dragging a finger scrolls the home and the pages (sideways, up and down)',
                'On phones and in the browser: a Back button in the top corner, away from the home',
                'Background trailer: when one trailer cannot be fetched, the film\'s next one is tried']
        },
        {
            version: '0.65.0', date: '2026-12-16',
            pt: ['Parar alguns segundos num filme ou série da tela inicial toca o trailer no fundo, com som (como no Google TV)',
                'Continuar assistindo guarda até 40 itens',
                'Filmes em alta mostra só filmes já lançados',
                'Novidades e Filmes sem repetidos: as cópias de um filme (4K, dublado, legendado) viram um cartão só',
                'Qualidade inclui as cópias legendadas [L]; uma cópia mais antiga aparece como "(outra versão)"',
                'Séries com versão legendada [L] têm o botão Versão: Legendada / Dublada na página'],
            en: ['Resting a few seconds on a movie or series on the home plays its trailer in the background, with sound (as on Google TV)',
                'Continue watching keeps up to 40 items',
                'Trending movies shows only movies already released',
                'New and Movies without repeats: a film\'s copies (4K, dubbed, subtitled) are one card',
                'Quality includes the subtitled [L] copies; an older copy shows as "(other version)"',
                'Series with a subtitled [L] version have a Version: Subtitled / Dubbed button on their page']
        },
        {
            version: '0.64.1', date: '2026-12-14',
            pt: ['A faixa de canais não some mais enquanto você continua navegando depois de trocar de canal'],
            en: ['The channel strip no longer goes away while you keep browsing after switching channel']
        },
        {
            version: '0.64.0', date: '2026-12-14',
            pt: ['Filmes e séries têm o botão ★ Favoritar (e Remover dos favoritos) na própria página',
                'Ao trocar de aba, o alto da tela já mostra o primeiro canal ou título, sem ficar preto',
                'Com "agrupar por categoria", os canais com guia vêm primeiro e depois por nome (SporTV antes de SporTV 2)',
                'OK durante um canal mostra o guia do canal (o que passa, a seguir) em cima da faixa de canais',
                '↑ na faixa de canais: favoritar o canal e trocar a qualidade, sem precisar segurar OK',
                'Na faixa, ↓ troca de grupo; ← no primeiro canal volta ao grupo anterior'],
            en: ['Movies and series have a ★ Favorite (and Remove from favorites) button on their page',
                'Switching tabs, the top of the screen shows the first channel or title at once, never black',
                'With "group by category", channels with a guide come first, then by name (SporTV before SporTV 2)',
                'OK while watching a channel shows its guide (what is on, what comes next) over the channel strip',
                '↑ on the channel strip: favorite the channel and change its quality, no need to hold OK',
                'On the strip, ↓ changes group; ← on the first channel goes back to the group before']
        },
        {
            version: '0.63.0', date: '2026-12-14',
            pt: ['O menu antigo não aparece mais enquanto uma página carrega, quando um filme termina ou ao voltar de um canal que ainda estava abrindo',
                'Continuar um filme ou série em outra TV começa de onde parou: se a TV ignorar o ponto de início, o tvlive pula para lá e não apaga onde você estava',
                'O cursor do controle (Magic Remote, mouse) funciona em todas as abas do alto',
                'Sobre fica dentro da tela inicial, embaixo das abas: ↓ chega em Verificar atualização e nas novidades',
                'Outras TVs mostra cada TV pelo nome, se está ligada ou desligada, o que está passando e há quanto tempo',
                'Atores sem o destaque no alto: mais atores na tela',
                'Filmes e séries legendados ([L]) não ligam as legendas sozinhos por cima das que já vêm na imagem',
                'Nova opção no painel (Fontes): agrupar os canais da lista por categoria (Esportes, Abertos, Notícias, Filmes e Séries…)'],
            en: ['The old menu no longer shows while a page loads, when a movie ends or when going back from a channel still opening',
                'Continuing a movie or series on another TV starts where it stopped: if the TV ignores the starting point, tvlive jumps there and does not erase where you were',
                'The remote\'s pointer (Magic Remote, mouse) works on every tab at the top',
                'About lives inside the home, under the tabs: ↓ reaches Check for updates and the notes',
                'Other TVs shows each TV by name, whether it is on or off, what it plays and for how long',
                'Actors without the highlight at the top: more actors on screen',
                'Subtitled movies and series ([L]) no longer turn subtitles on by themselves over the ones in the picture',
                'New option in the admin (Sources): group the playlist\'s channels by category (Sports, Open TV, News, Movies & Series…)']
        },
        {
            version: '0.62.1', date: '2026-12-14',
            pt: ['A imagem do Mosaico (e de outras câmeras que ainda estão ligando) não fica mais preta: espera as câmeras aparecerem',
                'Canais mais limpo: o programa aparece numa linha embaixo do nome do canal, "A seguir" vem por último e as fileiras sem o "Canais |"'],
            en: ['The Mosaic\'s picture (and other cameras still starting) is no longer black: it waits for the cameras to appear',
                'A cleaner Channels: the programme is a line under the channel\'s name, "Next" comes last and rows lose the "Canais |"']
        },
        {
            version: '0.62.0', date: '2026-12-14',
            pt: ['Todas as abas viraram telas: Canais (com o que passa agora), Filmes e Séries por categoria, Rádios, Câmeras, Atores, Outras TVs e Buscar; o menu antigo saiu',
                'OK durante um canal mostra a faixa de canais embaixo: ←/→ escolhem, ↑/↓ trocam de grupo, OK troca de canal',
                'Segure OK num cartão para favoritar (e escolher a qualidade de um canal)',
                'Cartões de filmes e séries sem imagem buscam a imagem no TMDB; as câmeras mostram uma imagem do vídeo; o logo do canal aparece grande no alto',
                'No navegador e no celular também'],
            en: ['Every tab is now a screen: Channels (with what is on now), Movies and Series by category, Radios, Cameras, Actors, Other TVs and Search; the old menu is gone',
                'OK while a channel plays shows the channel strip at the bottom: ←/→ choose, ↑/↓ change group, OK switches channel',
                'Hold OK on a card to favorite it (and pick a channel\'s quality)',
                'Movie and series cards without a picture get one from TMDB; cameras show a frame of their video; a channel\'s logo shows large at the top',
                'In the browser and on phones too']
        },
        {
            version: '0.61.1', date: '2026-12-14',
            pt: ['A tela inicial abre na hora: mostra as fileiras da última vez e cada uma se atualiza quando chega; Em alta não segura as outras',
                'Ao abrir, o cursor começa nas abas do alto; ↓ volta ao último cartão onde você estava, mesmo depois de desligar a TV'],
            en: ['The home opens at once: it shows last time\'s rows and each one updates as it arrives; Trending no longer holds the others back',
                'On opening, the cursor starts on the tabs at the top; ↓ returns to the last card you were on, even after the TV was off']
        },
        {
            version: '0.61.0', date: '2026-12-14',
            pt: ['O tvlive abre numa tela inicial como a do Google TV: abas no alto (Buscar, Início, Canais, Filmes…) e, no Início, Continuar assistindo, Favoritos, Novidades e Em alta',
                'Voltar durante um canal ou filme para e retorna à tela inicial, no cartão de onde veio; o filme guarda onde parou',
                'As abas Canais, Filmes, Séries, Rádios, Câmeras, Atores, Outras TVs e Buscar ainda abrem a lista de antes (viram telas nas próximas versões)'],
            en: ['tvlive opens on a home like Google TV\'s: tabs on top (Search, Home, Channels, Movies…) and, on Home, Continue watching, Favorites, New and Trending',
                'Back while a channel or movie plays stops it and returns to the home, on the card it came from; the movie keeps where it stopped',
                'The Channels, Movies, Series, Radios, Cameras, Actors, Other TVs and Search tabs still open the list as before (they become screens in the next versions)']
        },
        {
            version: '0.60.2', date: '2026-12-14',
            pt: ['Em alta com cara de Google TV: a imagem do título escolhido ocupa a tela, com o nome grande e "Com" os atores principais, e cartões largos embaixo'],
            en: ['Trending looks like Google TV: the chosen title\'s picture fills the screen, with its name large and "With" its leading actors, and wide cards below']
        },
        {
            version: '0.60.1', date: '2026-12-13',
            pt: ['As capas de Em alta aparecem também nas TVs LG', 'Em alta rola como um app de streaming: a fileira escolhida sobe para o topo e as capas deslizam para o lado'],
            en: ['Trending\'s posters show on LG TVs too', 'Trending scrolls like a streaming app: the chosen row slides to the top and the posters slide sideways']
        },
        {
            version: '0.60.0', date: '2026-12-13',
            pt: ['Em alta virou uma tela, como a de um app de streaming: OK no menu abre fileiras de capas (Filmes em alta, Séries em alta, Nos cinemas, os serviços), com o destaque em cima; ←/→ e ↑/↓ escolhem, OK abre, Voltar retorna à tela'],
            en: ['Trending is now a screen, like a streaming app\'s: OK in the menu opens rows of posters (Trending movies, Trending series, In cinemas, the services) with the highlighted title on top; ←/→ and ↑/↓ choose, OK opens, Back returns to the screen']
        },
        {
            version: '0.59.2', date: '2026-12-13',
            pt: ['Em alta não falha mais ao abrir ("Não foi possível carregar Em alta")'],
            en: ['Trending no longer fails to open ("Could not load Trending")']
        },
        {
            version: '0.59.1', date: '2026-12-13',
            pt: ['Na página de uma série, "Temporada 10 · 2026" e as outras temporadas com dois dígitos cabem numa linha só'],
            en: ['On a series\' page, "Temporada 10 · 2026" and the other two-digit seasons fit on one line']
        },
        {
            version: '0.59.0', date: '2026-12-13',
            pt: ['Novo no menu: Em alta, com os filmes e séries do momento, o que está nos cinemas e o que é popular nos serviços de streaming; ▶ no que a sua lista tem',
                'Um título que a lista não tem abre uma página com sinopse, elenco e trailer; o mesmo nos filmes de um ator ou de uma coleção',
                'Numa TV com restrições, um título bloqueado aparece com "com PIN" e toca depois do PIN do administrador, até parar de tocar'],
            en: ['New in the menu: Trending, with the movies and series of the moment, what is in cinemas and what is popular on the streaming services; ▶ on what your playlist has',
                'A title the playlist lacks opens a page with its synopsis, cast and trailer; the same from an actor\'s films or a film series',
                'On a TV with restrictions, a blocked title shows "needs PIN" and plays after the admin PIN, until it stops playing']
        },
        {
            version: '0.58.3', date: '2026-12-13',
            pt: ['No celular em pé, o menu vira uma fileira que rola para o lado, com os nomes inteiros'],
            en: ['On an upright phone the menu is a row that scrolls sideways, with whole names']
        },
        {
            version: '0.58.2', date: '2026-12-13',
            pt: ['Os botões Pular abertura, Pular resumo, Pular créditos e Próximo episódio ganharam o ícone de pular'],
            en: ['The Skip intro, Skip recap, Skip credits and Next episode buttons now have a skip icon']
        },
        {
            version: '0.58.1', date: '2026-12-13',
            pt: ['Outras TVs mostra também o filme ou a série que cada TV assiste (ou assistiu por último); OK abre a página dele'],
            en: ['Other TVs also shows the movie or series each TV watches (or watched last); OK opens its page']
        },
        {
            version: '0.58.0', date: '2026-12-13',
            pt: ['Novo menu Atores: os atores dos filmes e séries já abertos, por letra; OK abre a página do ator',
                'Buscar também encontra atores pelo nome',
                'Sobre abre direto com OK, sem a linha "OK: abrir Sobre"',
                'Ao fim de um filme ou do último episódio, a página dele volta sem ligar um canal por trás; o menu fica aberto até escolher algo',
                'Botões Pular abertura, Pular resumo, Pular créditos e Próximo episódio (OK pula), com os tempos do TheIntroDB ou da legenda',
                'Um filme ou episódio pausado não vira mais um canal quando a TV esconde o app (proteção de tela, outra entrada) e o mostra de novo'],
            en: ['New Actors menu: the actors of the movies and series opened so far, by letter; OK opens the actor\'s page',
                'Search also finds actors by name',
                'About opens straight away with OK, without the "OK: open About" row',
                'When a movie or a series\' last episode ends, its page comes back with no channel tuned behind it; the menu stays open until something is picked',
                'Skip intro, Skip recap, Skip credits and Next episode buttons (OK skips), timed by TheIntroDB or the subtitle',
                'A paused movie or episode no longer turns into a channel when the TV hides the app (screen saver, another input) and shows it again']
        },
        {
            version: '0.57.7', date: '2026-12-10',
            pt: ['Séries com o mesmo nome em vários países (Pesadelo na Cozinha) mostram as informações da versão brasileira'],
            en: ['Series sharing a name across countries (Pesadelo na Cozinha) show the Brazilian version\'s details']
        },
        {
            version: '0.57.6', date: '2026-12-10',
            pt: ['Novidades: cada dia em ordem alfabética'],
            en: ['What\'s new: each day in alphabetical order']
        },
        {
            version: '0.57.5', date: '2026-12-10',
            pt: ['Novidades e Câmeras não mostram mais itens "tvlive_vod_…" (streams internos do tvlive)'],
            en: ['What\'s new and Cameras no longer show "tvlive_vod_…" items (tvlive\'s internal streams)']
        },
        {
            version: '0.57.4', date: '2026-12-10',
            pt: ['Canais não acusam mais "sem sinal" nos primeiros segundos enquanto começam'],
            en: ['Channels no longer report "no signal" in their first seconds while they start']
        },
        {
            version: '0.57.3', date: '2026-12-10',
            pt: ['Pausado num episódio: também a série (ano, gênero e sinopse) junto com o episódio'],
            en: ['Paused on an episode: the series too (year, genre and synopsis) with the episode']
        },
        {
            version: '0.57.2', date: '2026-12-10',
            pt: ['No menu, OK no filme ou série que está passando abre a página dele; Assistir/Continuar ali volta para onde parou'],
            en: ['In the menu, OK on the movie or series playing opens its page; Play/Continue there goes back to where it was']
        },
        {
            version: '0.57.1', date: '2026-12-10',
            pt: ['Filmes volta a abrir (dava "Não foi possível abrir agora")'],
            en: ['Movies opens again (it said "Could not open it now")']
        },
        {
            version: '0.57.0', date: '2026-12-10',
            pt: ['Cada filme aparece uma vez só: Assistir toca a melhor cópia (4K dublado, depois dublado, depois legendado)',
                'Botão Qualidade na página do filme para escolher outra cópia; a escolha fica guardada',
                'Se a cópia não abrir, a TV passa sozinha para a próxima, do mesmo ponto',
                'O Sobre conta canais, filmes e séries uma vez só, sem as cópias',
                'O app e o servidor agora têm o mesmo número de versão'],
            en: ['Each film shows once: Play plays its best copy (4K dubbed, then dubbed, then subtitled)',
                'A Quality button on the film\'s page picks another copy; the choice is kept',
                'If a copy does not open, the TV moves to the next one by itself, from the same point',
                'About counts channels, movies and series once, without their copies',
                'The app and the server now share one version number']
        },
        {
            version: '0.48.0', date: '2026-12-10',
            pt: ['Novidades mostra uma linha do tempo: o que chegou em cada dia (Hoje, Ontem…), antes dos tipos',
                'Os detalhes do filme ou série, abertos com ↑, fecham junto com a barra de tempo'],
            en: ['What\'s new shows a timeline: what arrived each day (Today, Yesterday…), before the types',
                'A movie\'s or series\' details, opened with ↑, close together with the timeline bar']
        },
        {
            version: '0.47.1', date: '2026-12-10',
            pt: ['Verificar atualização (Sobre) oferece a nova versão na hora, mesmo com um filme passando'],
            en: ['Check for update (About) offers the new version at once, even with a movie playing']
        },
        {
            version: '0.47.0', date: '2026-12-10',
            pt: ['Canal com a imagem travada: a TV passa sozinha para outra qualidade do canal',
                'Coleções de filmes abrem o filme certo (Duna 2021 não abre mais o de 1984)',
                'Novidades aqui no Sobre em tópicos, com rolagem: ↑ e ↓'],
            en: ['A channel whose picture freezes: the TV moves to another quality of it by itself',
                'Film collections open the right film (Dune 2021 no longer opens the 1984 one)',
                'What is new here in About as bullets, scrolling with ↑ and ↓']
        },
        {
            version: '0.46.0', date: '2026-12-10',
            pt: ['Trocar a qualidade de um canal: OK e OK de novo no canal que está passando',
                'Canal fora do ar: a TV passa sozinha para outra qualidade do mesmo canal',
                'A tela de carregamento avisa quando é um trailer',
                'Trailers em português do Brasil (sem português de Portugal); senão, em inglês',
                'No projetor, os três pontinhos (…) ficam na linha do texto',
                'Novidades de cada versão aqui no Sobre'],
            en: ['Change a channel\'s quality: OK, then OK again on the channel playing',
                'A channel off the air: the TV moves to another quality of it by itself',
                'The loading screen says when it is a trailer',
                'Trailers in Brazilian Portuguese (never Portugal\'s); else in English',
                'On the projector, the three dots (…) sit on the line of text',
                'What is new in each version, here in About']
        },
        {
            version: '0.45.0', date: '2026-12-10',
            pt: ['Fotos dos atores e capas aparecem também no projetor',
                'O elenco mostra até 20 atores e rola para os lados',
                'Com os detalhes abertos, ↓ abre as legendas'],
            en: ['Actor photos and posters show on the projector too',
                'The cast shows up to 20 actors and scrolls sideways',
                'With the details up, ↓ opens the subtitles']
        },
        {
            version: '0.44.0', date: '2026-12-10',
            pt: ['Menu reorganizado e nova tela Sobre', 'O filme que você estava vendo aparece no menu'],
            en: ['A reorganised menu and a new About screen', 'The movie you were watching shows in the menu']
        },
        {
            version: '0.43.0', date: '2026-12-09',
            pt: ['Detalhes do episódio ao pausar', 'O trailer volta de onde parou'],
            en: ['Episode details when paused', 'A trailer goes on from where it stopped']
        },
        {
            version: '0.42.0', date: '2026-12-09',
            pt: ['Play e Pause do controle funcionam em qualquer tela', 'Coleções de filmes (todos os filmes da série)'],
            en: ['The remote\'s Play and Pause work on any screen', 'Film collections (every film of the series)']
        }
    ];
})(typeof window !== 'undefined' ? window : this);
