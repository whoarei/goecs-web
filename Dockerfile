FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go build-clients.sh ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/ ./web/
RUN sh build-clients.sh && go test ./... && CGO_ENABLED=0 go build -trimpath -o /web .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates curl bash unzip bind-tools iputils util-linux grep openssl
WORKDIR /usr/local/bin
COPY engine.sh .
ARG TARGETARCH
RUN sh engine.sh "$TARGETARCH"
COPY librespeed.sh .
RUN sh librespeed.sh "$TARGETARCH"
COPY --from=build /web /usr/local/bin/goecs-web
WORKDIR /data
ENV WEB_ADDR=0.0.0.0:8787
ENTRYPOINT ["goecs-web"]
