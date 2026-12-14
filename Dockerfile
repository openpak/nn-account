# syntax=docker/dockerfile:1
# The Go adapter (cmd/nn-account). The legacy TypeScript runtime under src/ is not built here.

FROM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
WORKDIR /src
RUN --mount=type=cache,target=/go/pkg/mod/ \
	--mount=type=bind,source=go.sum,target=go.sum \
	--mount=type=bind,source=go.mod,target=go.mod \
	go mod download -x
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod/ \
	CGO_ENABLED=0 go build -trimpath -o /out/nn-account ./cmd/nn-account
RUN --mount=type=cache,target=/go/pkg/mod/ \
	CGO_ENABLED=0 go build -trimpath -o /out/nn-handle-migrate ./cmd/nn-handle-migrate

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
RUN addgroup -S app && adduser -S -G app app && apk add --no-cache ca-certificates
USER app
COPY --from=build /out/nn-account /usr/local/bin/nn-account
COPY --from=build /out/nn-handle-migrate /usr/local/bin/nn-handle-migrate
EXPOSE 7001 8001
ENTRYPOINT ["/usr/local/bin/nn-account"]
