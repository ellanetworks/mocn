FROM golang:1.27.4-bookworm

RUN apt-get update \
  && apt-get install -y --no-install-recommends bzip2 curl gcc make pkg-config libssl-dev libcurl4-openssl-dev \
    libldap-dev iproute2 util-linux \
  && rm -rf /var/lib/apt/lists/*

COPY strongswan.env build.sh strongswan.conf /src/ipsec/
RUN /src/ipsec/build.sh /strongswan && cp -a /strongswan/. / && rm -rf /strongswan
