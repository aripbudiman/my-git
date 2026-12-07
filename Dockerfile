# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web ./web
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /mygit .

FROM alpine:3.22
RUN apk add --no-cache git openssh-client ca-certificates
COPY --from=build /mygit /usr/local/bin/mygit
ENTRYPOINT ["mygit", "-no-open"]
