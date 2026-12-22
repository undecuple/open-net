# Build from the repository root: docker build -f docker/Dockerfile -t open-net .  (docker/README.md)
# Both bases are pinned by digest (the multi-arch index). Dependabot's docker ecosystem
# updates the tag and the digest together; do not edit the digest by hand.
FROM golang:1.27-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build
WORKDIR /src
COPY go.mod .
COPY server/ server/
RUN cd server && CGO_ENABLED=0 go build -o /open-net .

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
# A fixed, unprefixed uid/gid so a compose file can say `user: "10001:10001"`. No home, no shell.
RUN addgroup -S -g 10001 open-net && adduser -S -D -H -u 10001 -G open-net -s /sbin/nologin open-net \
 && install -d -o 10001 -g 10001 -m 0700 /var/lib/open-net
# /var/lib/open-net is where a score file goes (OPEN_NET_DB=file:/var/lib/open-net/scores.json) when a volume is mounted there;
# a new named volume takes this owner and mode. This folder is only in the image; the systemd unit's is /var/lib/psnr.
COPY --from=build /open-net /usr/local/bin/open-net
USER 10001:10001
EXPOSE 36100/tcp 36100/udp 36101/tcp
# Settings come from OPEN_NET_* variables (the old PSNR_* names still work;
# docs/running.md). The status page is off unless OPEN_NET_HTTP is set
# (36101 is its usual port); off localhost, set OPEN_NET_HTTP_TOKEN too.
ENTRYPOINT ["open-net"]
