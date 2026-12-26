FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /collector .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /collector /collector
EXPOSE 4317
HEALTHCHECK --interval=10s --timeout=4s --start-period=30s --retries=3 CMD ["/collector", "healthcheck"]
ENTRYPOINT ["/collector"]
