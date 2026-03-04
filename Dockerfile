FROM alpine:3.19

RUN apk add --no-cache git openssh-client ca-certificates

COPY gitm /usr/local/bin/gitm

RUN chmod +x /usr/local/bin/gitm && \
    mkdir -p /root/.config/gitmultiverse

ENTRYPOINT ["gitm"]
