# Registry for the UBI base images. registry.redhat.io serves the same images to
# clusters whose image policy doesn't allow registry.access.redhat.com.
ARG UBI_REGISTRY=registry.access.redhat.com

# Stage 1: Build frontend
FROM ${UBI_REGISTRY}/ubi9/nodejs-20:latest AS frontend-builder
USER 0
WORKDIR /app
COPY package.json yarn.lock* ./
RUN npm install -g yarn && yarn install --frozen-lockfile || yarn install
COPY tsconfig.json webpack.config.ts vitest.config.ts console-extensions.json ./
COPY src/ src/
RUN yarn test && NODE_ENV=production yarn build

# Stage 2: Build Go backend
FROM ${UBI_REGISTRY}/ubi9/go-toolset:1.25 AS backend-builder
USER 0
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY pkg/ pkg/
RUN go test ./... && CGO_ENABLED=0 GOOS=linux go build -o /backend ./cmd/backend/

# Stage 3: Final image
FROM ${UBI_REGISTRY}/ubi9/ubi-minimal:latest

LABEL org.opencontainers.image.title="MaaS Client Plugin"
LABEL org.opencontainers.image.description="OpenShift Console Plugin for RHOAI Models-as-a-Service subscriptions and API keys"

WORKDIR /app
COPY --from=backend-builder /backend /app/backend
COPY --from=frontend-builder /app/dist /app/dist

ENV PLUGIN_DIST_DIR=/app/dist
ENV PORT=9443

RUN chown -R 1001:0 /app && chmod -R g=u /app

USER 1001
EXPOSE 9443

CMD ["/app/backend"]
