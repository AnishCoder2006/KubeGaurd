# KubeGuard console image: Next.js standalone server on distroless Node (nonroot, no shell).
#
#   docker build -t kubeguard-console:dev console
#
# The build runs once on the build host (the standalone output is plain JavaScript); the runtime
# stage is per target platform (linux/amd64, linux/arm64).

FROM --platform=$BUILDPLATFORM node:25-alpine AS build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build

FROM gcr.io/distroless/nodejs22-debian12:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.title="kubeguard-console" \
      org.opencontainers.image.description="KubeGuard console: live decisions, approvals, tool pins and the audit log" \
      org.opencontainers.image.source="https://github.com/AnishCoder2006/KubeGaurd" \
      org.opencontainers.image.version="${VERSION}"
WORKDIR /app
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
COPY --from=build /app/.next/standalone ./
COPY --from=build /app/.next/static ./.next/static
USER 65532:65532
EXPOSE 3000
CMD ["server.js"]
