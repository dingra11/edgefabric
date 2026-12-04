FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/server .
FROM alpine:3.21
WORKDIR /app
RUN addgroup -S app && adduser -S -G app app && mkdir data && chown app:app data
COPY --from=build /out/server /app/server
COPY web /app/web
USER app
ENV ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/app/server"]
