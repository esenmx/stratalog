/// gRPC integration for stratalog: `LoggerGrpcInterceptor`.
library;

export 'package:stratalog/redact.dart'
    show defaultHeaderAllowlist, defaultRedactKeys, defaultSensitiveHeaders;

export 'src/grpc_interceptor.dart';
