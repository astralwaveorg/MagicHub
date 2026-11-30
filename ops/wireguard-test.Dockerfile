# Only for the optional two-peer acceptance; not installed in the Hub image.
FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends wireguard-tools iproute2 iputils-ping && rm -rf /var/lib/apt/lists/*
CMD ["sleep", "600"]
