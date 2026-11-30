# Static demonstration only; use a real HTTPS static host for public services.
FROM python:3.13-alpine AS site
WORKDIR /src
COPY tools/preview.py tools/
COPY brand/ brand/
COPY preview/ preview/
RUN python tools/preview.py build

FROM python:3.13-alpine
WORKDIR /site
COPY --from=site /src/dist/site/ ./
USER 65534:65534
EXPOSE 8080
CMD ["python", "-m", "http.server", "8080", "--bind", "0.0.0.0", "--directory", "/site"]
