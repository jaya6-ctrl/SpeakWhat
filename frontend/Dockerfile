# 可选：独立静态前端镜像（构建产物 + nginx，仅 SPA）。
# 默认的一键生产栈不使用本文件：它通过 frontend-build 服务构建到 webdist 卷，
# 再由 deploy/oneclick/nginx.conf 统一反代 /api、/ws、/rtc。
# 单独使用本镜像时，请在容器外将 /api、/ws、/rtc 反代到后端与 LiveKit。
FROM node:24-alpine AS build

WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY . .
ARG VITE_LIVEKIT_URL
ENV VITE_LIVEKIT_URL=$VITE_LIVEKIT_URL
RUN npm run build

FROM nginx:1.28-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80
