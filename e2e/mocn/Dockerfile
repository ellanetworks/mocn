FROM node:24 AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY ui/ ./
RUN npm run build

FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=ui /src/ui/dist ./ui/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go build -o /mocn ./cmd/mocn

FROM debian:trixie-slim AS charon
RUN apt-get update \
 && apt-get install -y --no-install-recommends bzip2 ca-certificates curl gcc make pkg-config libssl-dev \
    libcurl4-openssl-dev libldap-dev \
 && rm -rf /var/lib/apt/lists/*
COPY ipsec/strongswan.env ipsec/build.sh ipsec/strongswan.conf /src/ipsec/
RUN /src/ipsec/build.sh /strongswan

FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates iproute2 tcpdump procps libssl3t64 libcurl4t64 libldap2 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=charon /strongswan/ /
COPY --from=build /mocn /usr/local/bin/mocn
ENTRYPOINT ["mocn"]
CMD ["--config", "/mocn.yaml"]
