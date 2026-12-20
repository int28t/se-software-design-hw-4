FROM golang:1.27.1-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG SERVICE
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /bin/service ./cmd/${SERVICE}

FROM alpine:3.20
COPY --from=build /bin/service /service
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/service"]
