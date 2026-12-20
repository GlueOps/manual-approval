# Dev and CI tool images, read by the Makefile. Never built or used by consumers of the action.
# Kept in a Dockerfile so Renovate keeps the pins current.
FROM mirror.gcr.io/library/golang:1.26.12-trixie@sha256:b2c8c53becd3d01a624909c470eb30447fd04bbdd6785b24dfc6ec9842f73045 AS go
FROM docker.io/golangci/golangci-lint:v2.15.0@sha256:fbfcfd12a6f8d7f1b97b3362ca80fc2a244d46863148c73cb88e7793af96c481 AS lint
