# mirror.gcr.io (same digest as Docker Hub): consumers can't docker login before the runner builds this.
FROM mirror.gcr.io/library/golang:1.26.12-alpine3.24@sha256:331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef AS builder
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-mod=vendor GOPROXY=off GOTOOLCHAIN=local
COPY . .
RUN go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/app .

# Root variant: GitHub requires the default user for Docker actions.
FROM gcr.io/distroless/static-debian13:latest@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
COPY --from=builder /out/app /app
ENTRYPOINT ["/app"]
