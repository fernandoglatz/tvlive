/* Translations for the TV app: Portuguese and English, picked from the TV's
 * language (English for any other). ES5. */
(function (root) {
    'use strict';

    var catalogs = {
        en: {
            'pair.scan': 'Scan with your phone to link this TV',
            'shift.live': 'LIVE',
            'clock.date': '{day}, {month} {date}',
            'day.0': 'Sun',
            'day.1': 'Mon',
            'day.2': 'Tue',
            'day.3': 'Wed',
            'day.4': 'Thu',
            'day.5': 'Fri',
            'day.6': 'Sat',
            'month.0': 'Jan',
            'month.1': 'Feb',
            'month.2': 'Mar',
            'month.3': 'Apr',
            'month.4': 'May',
            'month.5': 'Jun',
            'month.6': 'Jul',
            'month.7': 'Aug',
            'month.8': 'Sep',
            'month.9': 'Oct',
            'month.10': 'Nov',
            'month.11': 'Dec',
            'conflict.title': '{tv} is watching {channel}',
            'conflict.text': 'Your playlist is at its limit of channels at once.',
            'conflict.join': 'Watch {channel} together',
            'conflict.force': 'Switch anyway ({tv} stops)',
            'conflict.cancel': 'Cancel',
            'taken.title': '{tv} switched to {channel}',
            'taken.text': 'Your playlist allows a limited number of channels at once.',
            'taken.follow': 'Watch {channel}',
            'taken.ok': 'OK',
            'follow.changed': '{tv} changed the channel to {channel}',
            'msg.stopped': 'Stopped: another TV is using the playlist.',
            'msg.pickAnother': 'Pick another channel.',
            'pair.approve': 'Or type this code in tvlive › TVs:',
            'loading': 'Loading…',
            'list.groups': 'Groups',
            'list.otherGroup': 'Other',
            'info.hint': 'Point your phone camera here to open the tvlive panel',
            'info.versions': 'App {app} · Server {server}',
            'stats.title': 'Signal',
            'stats.nothing': 'Nothing playing',
            'stats.noVideo': 'Video —',
            'stats.audio': 'Audio {codec}',
            'stats.noAudio': 'No audio',
            'msg.noChannel': 'Channel {n} does not exist',
            'msg.offline': 'Cannot reach the tvlive server, retrying…',
            'msg.empty': 'No visible channels. Pick the channels in the tvlive panel.',
            'msg.noSignal': 'No signal ({what}), retrying…',
            'exit.title': 'Exit tvlive?',
            'exit.yes': 'Exit',
            'exit.no': 'Cancel',
            'msg.favoriteFailed': 'Could not save the favorite',
            'menu.search': 'Search',
            'menu.favorites': 'Favorites',
            'menu.tvs': 'Other TVs',
            'menu.guide': 'Guide',
            'menu.all': 'All channels',
            'list.favorites': 'Favorites',
            'list.tvs': 'Other TVs',
            'list.noTvs': 'No other TV is watching anything now',
            'list.search': 'Search: {q}',
            'list.noFavorites': 'No favorites yet: press ← on a channel and OK on its ☆',
            'list.noResults': 'Nothing found',
            'search.hint': 'Type a channel name',
            'epg.title': 'Guide',
            'epg.loading': 'Loading the guide…',
            'epg.none': 'No guide for this channel',
            'epg.failed': 'Could not load the guide'
        },
        pt: {
            'pair.scan': 'Escaneie com o celular para vincular esta TV',
            'shift.live': 'AO VIVO',
            'clock.date': '{day}, {date} {month}',
            'day.0': 'dom',
            'day.1': 'seg',
            'day.2': 'ter',
            'day.3': 'qua',
            'day.4': 'qui',
            'day.5': 'sex',
            'day.6': 'sáb',
            'month.0': 'jan',
            'month.1': 'fev',
            'month.2': 'mar',
            'month.3': 'abr',
            'month.4': 'mai',
            'month.5': 'jun',
            'month.6': 'jul',
            'month.7': 'ago',
            'month.8': 'set',
            'month.9': 'out',
            'month.10': 'nov',
            'month.11': 'dez',
            'conflict.title': '{tv} está assistindo {channel}',
            'conflict.text': 'Sua lista está no limite de canais ao mesmo tempo.',
            'conflict.join': 'Assistir {channel} junto',
            'conflict.force': 'Trocar mesmo assim ({tv} para)',
            'conflict.cancel': 'Cancelar',
            'taken.title': '{tv} trocou para {channel}',
            'taken.text': 'Sua lista permite um número limitado de canais ao mesmo tempo.',
            'taken.follow': 'Assistir {channel}',
            'taken.ok': 'OK',
            'follow.changed': '{tv} mudou o canal para {channel}',
            'msg.stopped': 'Parado: outra TV está usando a lista.',
            'msg.pickAnother': 'Escolha outro canal.',
            'pair.approve': 'Ou digite este código em tvlive › TVs:',
            'loading': 'Carregando…',
            'list.groups': 'Grupos',
            'list.otherGroup': 'Outros',
            'info.hint': 'Aponte a câmera do celular para abrir o painel do tvlive',
            'info.versions': 'App {app} · Servidor {server}',
            'stats.title': 'Sinal',
            'stats.nothing': 'Nada tocando',
            'stats.noVideo': 'Vídeo —',
            'stats.audio': 'Áudio {codec}',
            'stats.noAudio': 'Sem áudio',
            'msg.noChannel': 'Canal {n} não existe',
            'msg.offline': 'Sem conexão com o servidor tvlive, tentando de novo…',
            'msg.empty': 'Nenhum canal visível. Escolha os canais no painel do tvlive.',
            'msg.noSignal': 'Sem sinal ({what}), tentando de novo…',
            'exit.title': 'Sair do tvlive?',
            'exit.yes': 'Sair',
            'exit.no': 'Cancelar',
            'msg.favoriteFailed': 'Não foi possível salvar o favorito',
            'menu.search': 'Buscar',
            'menu.favorites': 'Favoritos',
            'menu.tvs': 'Outras TVs',
            'menu.guide': 'Guia',
            'menu.all': 'Todos os canais',
            'list.favorites': 'Favoritos',
            'list.tvs': 'Outras TVs',
            'list.noTvs': 'Nenhuma outra TV assistindo agora',
            'list.search': 'Busca: {q}',
            'list.noFavorites': 'Nenhum favorito ainda: aperte ← num canal e OK na ☆',
            'list.noResults': 'Nada encontrado',
            'search.hint': 'Digite o nome do canal',
            'epg.title': 'Guia',
            'epg.loading': 'Carregando o guia…',
            'epg.none': 'Sem guia para este canal',
            'epg.failed': 'Não foi possível carregar o guia'
        }
    };

    // pick(tag): 'pt' for any Portuguese tag ("pt", "pt-BR", "pt_BR"), else 'en'.
    function pick(tag) {
        return /^pt([-_]|$)/i.test(String(tag || '')) ? 'pt' : 'en';
    }

    // create(lang): t(key, vars) for that language; {name} placeholders come from vars.
    function create(lang) {
        var cat = catalogs[lang] || catalogs.en;
        return function t(key, vars) {
            var msg = cat.hasOwnProperty(key) ? cat[key] : catalogs.en[key];
            if (msg === undefined) {
                return '[[' + key + ']]';
            }
            return msg.replace(/\{(\w+)\}/g, function (all, name) {
                return vars && vars[name] != null ? String(vars[name]) : all;
            });
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.I18n = { create: create, pick: pick, catalogs: catalogs };
})(typeof window !== 'undefined' ? window : this);
