/* What changed in each version of the TV app, for the people watching (Sobre shows the
   newest; a start on a new version says it was updated). Newest first; every entry has
   the same lines in Portuguese and English. Add an entry with every new version. ES5. */
(function (root) {
    'use strict';
    root.TvLive = root.TvLive || {};
    root.TvLive.Notes = [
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
