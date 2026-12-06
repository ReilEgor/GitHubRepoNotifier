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
ENTRYPOINT ["/service"]
