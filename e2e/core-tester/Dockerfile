FROM golang:1.27-trixie AS fetch
ARG CORE_COMMIT=b4fb4a7fecfd6406ff1e91ebf5d78d5e3dca02a5
WORKDIR /src
RUN git init -q . \
 && git remote add origin https://github.com/ellanetworks/core.git \
 && git fetch -q --depth 1 origin "$CORE_COMMIT" \
 && git checkout -q FETCH_HEAD \
 && rm -rf .git

FROM scratch AS core
COPY --from=fetch /src /

FROM golang:1.27-trixie AS build
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends libpcap-dev \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY --from=core . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -o /out/core-tester ./cmd/core-tester

FROM debian:trixie-slim
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates iptables iproute2 iputils-ping libpcap0.8t64 tcpdump \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/core-tester /usr/local/bin/core-tester
ENTRYPOINT ["sleep", "infinity"]
