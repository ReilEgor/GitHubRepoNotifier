# One image per service, built from the repository root: docker build --build-arg SERVICE=<name> --build-arg COMMIT=<sha> .
# scripts/check.sh images builds all three; CI publishes them.

FROM golang:1.25-alpine AS build
ARG SERVICE
ARG COMMIT=dev
WORKDIR /src
COPY . .
RUN test -n "$SERVICE" || { echo "build arg SERVICE is required" >&2; exit 1; }
# A static binary: the runtime image has no C library.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=linux go build -trimpath \
	-ldflags "-s -w -X github.com/ReilEgor/GitHubRepoNotifier/shared/buildinfo.Commit=$COMMIT" \
	-o /out/service "./services/$SERVICE/cmd/$SERVICE"

# No shell and no package manager; the process runs as an unprivileged user.
FROM gcr.io/distroless/static-debian12:nonroot
ARG SERVICE
ARG COMMIT=dev
LABEL org.opencontainers.image.source="https://github.com/ReilEgor/GitHubRepoNotifier" \
	org.opencontainers.image.revision="$COMMIT" \
	org.opencontainers.image.title="reponotifier-$SERVICE"
COPY --from=build /out/service /service
USER nonroot:nonroot
# The binary does everything itself (docs/spec/delivery.md): run = blocking migrations, then the server.
ENTRYPOINT ["/service"]
CMD ["run"]
# Healthy means /readyz answers 200: the migrations are applied and the dependencies answer. Traefik routes only to
# healthy containers, and the deploy agent waits for it. During start-period failures do not count, and the check runs
# every second, so a new copy turns healthy as soon as it is ready.
HEALTHCHECK --interval=10s --timeout=5s --retries=3 --start-period=5m --start-interval=1s CMD ["/service", "healthcheck"]
