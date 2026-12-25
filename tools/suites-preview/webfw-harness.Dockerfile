# The-benchmarker's own tooling (ruby, rake, cucumber, zrk) in a container: the bench host has none of it.
# Build context: a web-frameworks checkout (for its Gemfile). Built with the legacy builder.
FROM docker:29-cli AS cli

FROM ruby:4.0
RUN apt-get -qq update && apt-get -qq install -y --no-install-recommends jq iproute2 psmisc util-linux curl ca-certificates make git libpq-dev >/dev/null
COPY --from=cli /usr/local/bin/docker /usr/local/bin/docker
RUN set -e; case "$(uname -m)" in \
      x86_64) s=e9c413ab227a0c32a50041ad45d764ef79c27a8d9664f3c5b80e9b4d7f07bd77 ;; \
      aarch64) s=9bb1ca6f124ae818e8e8eaee0ac4b682292b23fa1674c3687a07f8a5b220b627 ;; \
      *) echo "no zrk for $(uname -m)" >&2; exit 1 ;; esac; \
    curl -fsSL -o /tmp/zrk.tar.gz "https://github.com/zoxy-io/zrk/releases/download/v3.1.0/zrk-3.1.0-$(uname -m)-linux.tar.gz"; \
    echo "$s  /tmp/zrk.tar.gz" | sha256sum -c -; \
    mkdir /tmp/zrk && tar -xzf /tmp/zrk.tar.gz -C /tmp/zrk; \
    install -m 0755 "$(find /tmp/zrk -type f -name zrk | head -1)" /usr/local/bin/zrk; \
    rm -rf /tmp/zrk /tmp/zrk.tar.gz; zrk --version
WORKDIR /gems
COPY Gemfile ./
RUN bundle install --jobs 4 >/dev/null
WORKDIR /
