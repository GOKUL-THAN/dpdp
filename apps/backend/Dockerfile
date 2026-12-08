FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api
RUN mkdir -p /out/audit-documents

FROM gcr.io/distroless/base-debian12:nonroot
COPY --from=build /out/api /api
COPY --from=build --chown=65532:65532 /out/audit-documents /var/lib/global-privacy-os/audit-documents
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/api"]
