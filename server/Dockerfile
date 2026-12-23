# Build from the repository root (the web player needs the TV app in tv/):
#   docker build -f server/Dockerfile .
FROM golang:1.26-alpine AS build
RUN apk --no-cache add tzdata
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-w -s' -o /tvlive .

# Alpine, not scratch: trailers YouTube's embedded player cannot play on a TV are fetched
# with yt-dlp (Python) and merged with ffmpeg. yt-dlp is the latest release at build time:
# YouTube changes often break older ones, so rebuild when trailers stop coming.
# deno: yt-dlp solves YouTube's JavaScript challenges with it; without it many videos are
# refused with "HTTP Error 403: Forbidden" (2026-12-21).
FROM alpine:3.22
RUN apk --no-cache add ca-certificates tzdata python3 ffmpeg deno
ADD --chmod=755 https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp /usr/local/bin/yt-dlp
COPY --from=build /tvlive /tvlive
# The web player (/watch/): the TV app, served as it is.
COPY tv/index.html tv/app.html tv/config.xml tv/icon.png /watch/
COPY tv/src /watch/src
ENV TZ=UTC TVLIVE_LISTEN=:8080 TVLIVE_WATCH_DIR=/watch
EXPOSE 8080
ENTRYPOINT ["/tvlive"]
