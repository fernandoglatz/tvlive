# Cameras in the list's menu

## Why

The cameras showed up as one more group ("Câmeras (DVR)") inside "Todos os canais".
The user wants them as their own entry in the list's left menu, like Favoritos and
Recentes, and out of "Todos os canais".

## What changes

- **Menu:** Busca, Favoritos, Recentes, **Câmeras**, Outras TVs, Todos os canais.
  Câmeras is a flat list of every camera channel (`kind: camera`, the mosaic included).
- **Todos os canais** lists everything but the cameras; its groups column loses the
  cameras group.
- **The list opens where you are:** on Câmeras while a camera plays, else on Todos os
  canais.
- **Zapping follows where you are:** on a camera, CH+/CH- (and the arrows) step through
  the cameras only; on a TV channel they skip the cameras. Group jumps (left/right on a
  channel that cannot rewind) skip the cameras' group the same way. Favoritos zapping is
  unchanged, and typing a camera's number still tunes it.
- **Bug fix:** the go2rtc source import listed tvlive's own run-time streams
  (`tvlive_ch_<id>`, registered to play IPTV channels through go2rtc) as cameras. It now
  skips them; the next refresh marks the ones already imported as missing, which hides
  them from the TVs.

## Calls made

- Câmeras sits after Recentes (the entries about this house's channels first, then the
  other TVs, then everything).
- Search still looks through every channel, cameras included.
