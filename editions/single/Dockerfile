FROM alpine:3.22
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY tg-porchlight ./
ENTRYPOINT ["/app/tg-porchlight"]
