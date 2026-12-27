FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/joplin-server ./cmd/joplin-server

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/joplin-server /usr/local/bin/joplin-server
EXPOSE 22300
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/joplin-server"]
