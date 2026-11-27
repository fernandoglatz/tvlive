FROM golang:1.26-alpine AS build
RUN apk --no-cache add tzdata
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-w -s' -o /tvlive .

FROM scratch
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /tvlive /tvlive
ENV TZ=UTC TVLIVE_LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["/tvlive"]
