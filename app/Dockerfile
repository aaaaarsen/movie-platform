# syntax=docker/dockerfile:1
FROM docker.io/library/golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/movie-api .

FROM docker.io/library/alpine:3.20
RUN addgroup -S appgroup && adduser -S -G appgroup -H -s /sbin/nologin appuser
COPY --from=build /out/movie-api /usr/local/bin/movie-api
USER appuser:appgroup
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/movie-api"]
