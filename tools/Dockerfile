# Dev and CI tool images, read by the Makefile. Never built or used by consumers of the action.
# Kept in a Dockerfile so Dependabot keeps the pins current.
FROM mirror.gcr.io/library/golang:1.25.14-trixie@sha256:2c4c60ef415fbfa5e90300722293bef36c5e63fae17570ce18f580af933dbd73 AS go
FROM docker.io/golangci/golangci-lint:v2.15.0@sha256:fbfcfd12a6f8d7f1b97b3362ca80fc2a244d46863148c73cb88e7793af96c481 AS lint
