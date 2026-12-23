FROM oven/bun:1.2.22-alpine AS build
WORKDIR /app

COPY package.json bun.lock* ./
RUN bun install --frozen-lockfile || bun install

COPY . .
ARG VITE_RELAY_API_URL=http://localhost:8020
ENV VITE_RELAY_API_URL=$VITE_RELAY_API_URL
ARG VITE_MARKETING_HOST
ARG VITE_DASHBOARD_URL
ARG VITE_CONTACT_EMAIL
ARG VITE_WHATSAPP_NUMBER
ARG VITE_SOURCE_URL
RUN bun run build

FROM nginx:1.27-alpine AS runtime
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 80
HEALTHCHECK --interval=15s --timeout=3s --retries=5 CMD wget -qO- http://127.0.0.1/ > /dev/null || exit 1
