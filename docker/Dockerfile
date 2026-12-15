# Build from the repository root: docker build -f docker/Dockerfile -t re-psn .  (docker/README.md)
# Both bases are pinned by digest (the multi-arch index). Dependabot's docker ecosystem
# updates the tag and the digest together; do not edit the digest by hand.
FROM golang:1.27-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build
WORKDIR /src
COPY go.mod .
COPY server/ server/
RUN cd server && CGO_ENABLED=0 go build -o /re-psn .

FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
# A fixed, unprefixed uid/gid so a compose file can say `user: "10001:10001"`. No home, no shell.
RUN addgroup -S -g 10001 re-psn && adduser -S -D -H -u 10001 -G re-psn -s /sbin/nologin re-psn \
 && install -d -o 10001 -g 10001 -m 0700 /var/lib/re-psn
# /var/lib/re-psn is where a score file goes (RE_PSN_DB=file:/var/lib/re-psn/scores.json) when a volume is mounted there;
# a new named volume takes this owner and mode. This folder is only in the image; the systemd unit's is /var/lib/psnr.
COPY --from=build /re-psn /usr/local/bin/re-psn
USER 10001:10001
EXPOSE 36100/tcp 36100/udp 36101/tcp
# Settings come from RE_PSN_* variables (the old PSNR_* names still work;
# docs/running.md). The status page is off unless RE_PSN_HTTP is set
# (36101 is its usual port); off localhost, set RE_PSN_HTTP_TOKEN too.
ENTRYPOINT ["re-psn"]
