# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/edition-ai-bridge .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=build /out/edition-ai-bridge /usr/local/bin/edition-ai-bridge
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/edition-ai-bridge"]
