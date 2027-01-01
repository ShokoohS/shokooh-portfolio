ARG GO_VERSION=1.27

FROM golang:${GO_VERSION} AS build
WORKDIR /src

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./

ARG VERSION=dev
ENV CGO_ENABLED=0 GOOS=linux

RUN go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/api ./cmd/api
RUN go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate
RUN go build -trimpath -ldflags="-s -w" -o /out/seed-owner ./cmd/seed-owner

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
WORKDIR /app

COPY --from=build /out/api /app/api
COPY --from=build /out/migrate /app/migrate
COPY --from=build /out/seed-owner /app/seed-owner

USER nonroot:nonroot
EXPOSE 8080

ENTRYPOINT ["/app/api"]
