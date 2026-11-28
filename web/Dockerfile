FROM node:22-alpine AS build
WORKDIR /app

RUN corepack enable
COPY package.json pnpm-workspace.yaml ./
COPY web/package.json web/package.json
RUN pnpm install --frozen-lockfile=false

COPY . .
RUN pnpm --filter web build

FROM node:22-alpine
WORKDIR /app
ENV NODE_ENV=production
COPY --from=build /app/web/.output ./.output
RUN mkdir -p /app/data/power-sessions && chown -R node:node /app/data && chmod 700 /app/data/power-sessions
USER node
EXPOSE 3000
CMD ["node", ".output/server/index.mjs"]
