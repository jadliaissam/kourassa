# Kourassa web image: the SPA plus a same-origin reverse proxy to the API.
# Build context: web/.
#   docker build --build-arg REVISION=<git sha> -t kourassa-web web
FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
# Baked into the bundle (shown on the shell page). Placed after the source
# copy and npm ci so a new sha does not invalidate the dependency layer.
ARG REVISION=dev
ENV VITE_REVISION=${REVISION}
RUN npm run build

FROM nginx:1.30-alpine
# The image entrypoint renders /etc/nginx/templates/*.template into
# /etc/nginx/conf.d at start, substituting only the variables matched by
# NGINX_ENVSUBST_FILTER (nginx's own $variables survive).
#   API_UPSTREAM  where /app/, /healthz and /revision.txt are proxied
#   FILES_ORIGIN  origin of the files bucket (the API's S3_ENDPOINT, e.g.
#                 https://<account>.r2.cloudflarestorage.com): browsers upload
#                 to it and load images from it, so the CSP allows it in
#                 connect-src and img-src. Empty (default): no file storage.
#   VIDEO_FRAME_SRC  the video players a page may frame (CSP frame-src,
#                 M2-T05): the API's VIDEO_PROVIDERS' hosts. Set it to
#                 'none' to frame nothing.
#   NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 makes the entrypoint export
#   NGINX_LOCAL_RESOLVERS from /etc/resolv.conf (Docker/swarm DNS).
# Brotli is not used: the official image has no brotli module and Alpine's
# package conflicts with it, so responses are gzip-compressed only.
ENV NGINX_ENVSUBST_FILTER="API_UPSTREAM|NGINX_LOCAL_RESOLVERS|FILES_ORIGIN|VIDEO_FRAME_SRC" \
    NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 \
    API_UPSTREAM=http://srv-captain--kourassa-api:8080 \
    FILES_ORIGIN="" \
    VIDEO_FRAME_SRC="https://www.youtube-nocookie.com https://player.vimeo.com https://drive.google.com"
RUN rm -f /etc/nginx/conf.d/default.conf
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY nginx/security.conf nginx/proxy.conf /etc/nginx/snippets/
COPY --from=build /app/dist /usr/share/nginx/html
ARG REVISION=dev
LABEL org.opencontainers.image.source="https://github.com/jadliaissam/kourassa" \
      org.opencontainers.image.revision="${REVISION}"
# The web image's own sha; /revision.txt is the API's (proxied).
RUN printf '%s\n' "$REVISION" > /usr/share/nginx/html/web-revision.txt
EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q --spider http://127.0.0.1/web-revision.txt || exit 1
