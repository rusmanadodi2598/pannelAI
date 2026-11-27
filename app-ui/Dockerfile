# syntax=docker/dockerfile:1
FROM oven/bun:1.3.14-alpine AS deps
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile

FROM oven/bun:1.3.14-alpine AS build
WORKDIR /app
COPY --from=deps /app/node_modules ./node_modules
COPY . .
RUN bun run sync && bun run build

# build/ keluaran adapter-node TIDAK self-contained: ia meng-import
# @sveltejs/kit, @sveltejs/kit/node dan zod, jadi runtime butuh node_modules
# produksi. boot-log.ts (--preload) butuh 3 modul skema TS + package.json.
FROM oven/bun:1.3.14-alpine AS runtime
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --production --frozen-lockfile && bun pm cache rm
COPY --from=build /app/build ./build
COPY scripts/boot-log.ts ./scripts/boot-log.ts
COPY src/lib/schemas/env.ts src/lib/schemas/primitives.ts src/lib/schemas/sanitize.ts ./src/lib/schemas/
USER bun
EXPOSE 20128
CMD ["bun", "--preload", "./scripts/boot-log.ts", "build/index.js"]
