FROM hexpm/elixir:1.20.5-erlang-28.5.0.9-debian-trixie-20261123-slim@sha256:50310f905de9db90e8475dfa8c6171881abd234288bd616cecb134f8d7239f3f AS build
ENV MIX_ENV=prod
WORKDIR /src
# The Kafka client checks its records with a CRC written in C.
# hadolint ignore=DL3008
RUN apt-get update && apt-get install --yes --no-install-recommends cmake g++ git make && rm -rf /var/lib/apt/lists/*
RUN mix local.hex --force && mix local.rebar --force
COPY ws-gateway/mix.exs ws-gateway/mix.lock ./
COPY ws-gateway/config config
RUN mix deps.get --only prod --check-locked && mix deps.compile
COPY ws-gateway/lib lib
RUN mix release --path /service

FROM debian:trixie-20261123-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
# hadolint ignore=DL3008
RUN apt-get update && apt-get install --yes --no-install-recommends ca-certificates libstdc++6 openssl && rm -rf /var/lib/apt/lists/*
COPY --from=build --chown=65534:65534 /service /service
USER 65534
ENV LANG=C.UTF-8 RELEASE_DISTRIBUTION=none
ENTRYPOINT ["/service/bin/ws_gateway"]
CMD ["start"]
