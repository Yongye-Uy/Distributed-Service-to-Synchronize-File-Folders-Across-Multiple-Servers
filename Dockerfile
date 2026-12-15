# Local integration test images.
FROM golang:alpine AS web-build
WORKDIR /src
COPY server-1-web/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/web .

FROM golang:alpine AS coordinator-build
WORKDIR /src
COPY server-5-coordinator/go.mod server-5-coordinator/go.sum ./
RUN go mod download
COPY server-5-coordinator/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/coordinator .

FROM alpine:3.22 AS web
COPY --from=web-build /out/web /usr/local/bin/web
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/web"]

FROM alpine:3.22 AS coordinator
COPY --from=coordinator-build /out/coordinator /usr/local/bin/coordinator
RUN echo '*/3 * * * * /usr/local/bin/coordinator sync-pending >> /proc/1/fd/1 2>&1' > /etc/crontabs/root
ENTRYPOINT ["/bin/sh", "-c", "crond -b -l 8 && exec /usr/local/bin/coordinator"]

FROM alpine:3.22 AS ssh-fixture
RUN apk add --no-cache openssh-server openssh-keygen \
    && adduser -D file-sync \
    && passwd -d file-sync
COPY local/ssh-fixture.sh /usr/local/bin/ssh-fixture
RUN chmod +x /usr/local/bin/ssh-fixture
ENTRYPOINT ["/bin/sh", "/usr/local/bin/ssh-fixture"]
