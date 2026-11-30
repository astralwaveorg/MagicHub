ARG HUB_IMAGE
FROM ${HUB_IMAGE}
USER root
RUN apt-get update && apt-get install -y --no-install-recommends python3 curl && rm -rf /var/lib/apt/lists/*
COPY tools/hub-acceptance.py /tests/tools/
USER 10001:10001
ENV HUB_BINARY=/usr/local/bin/hub HUB_TEST_WEB=/web HUB_OMNISUB=http://omnisub:25500
ENTRYPOINT ["python3", "/tests/tools/hub-acceptance.py"]
