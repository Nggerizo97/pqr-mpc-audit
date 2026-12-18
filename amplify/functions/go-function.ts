import { execSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { fileURLToPath } from "node:url";
import { Duration, DockerImage } from "aws-cdk-lib";
import { Architecture, Code, Function as LambdaFunction, Runtime } from "aws-cdk-lib/aws-lambda";
import { defineFunction } from "@aws-amplify/backend";

const here = path.dirname(fileURLToPath(import.meta.url));
const goModuleDir = path.resolve(here, "../../backend-go");
let winStageDir: string | null = null;

function stagedGoDir(): string {
  if (!winStageDir) {
    winStageDir = fs.mkdtempSync(path.join(os.tmpdir(), "pqr-go-bundle-"));
    fs.cpSync(goModuleDir, winStageDir, { recursive: true });
    process.once("exit", () => {
      if (winStageDir) fs.rmSync(winStageDir, { recursive: true, force: true });
    });
  }
  return winStageDir;
}

export interface GoFunctionOptions {
  /** Directory under backend-go/cmd/lambda that holds the main package. */
  cmd: string;
  timeoutSeconds?: number;
  memoryMB?: number;
  resourceGroupName?: "data" | "auth" | "storage" | "function";
}

/**
 * Defines an Amplify Gen 2 function backed by a Go binary compiled for
 * provided.al2023 / arm64. Bundling runs `go build` locally (no Docker needed);
 * the Docker image is only a fallback when Go is not installed.
 */
export const defineGoFunction = (o: GoFunctionOptions) =>
  defineFunction(
    (scope) =>
      new LambdaFunction(scope, o.cmd, {
        functionName: undefined,
        runtime: Runtime.PROVIDED_AL2023,
        architecture: Architecture.ARM_64,
        handler: "bootstrap",
        timeout: Duration.seconds(o.timeoutSeconds ?? 15),
        memorySize: o.memoryMB ?? 256,
        code: Code.fromAsset(goModuleDir, {
          bundling: {
            image: DockerImage.fromRegistry("public.ecr.aws/docker/library/golang:1.22"),
            command: ["bash", "-c", `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -trimpath -ldflags='-s -w' -o /asset-output/bootstrap ./cmd/lambda/${o.cmd}`],
            local: {
              tryBundle(outputDir: string) {
                const cmd = `go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o "${path.join(outputDir, "bootstrap")}" ./cmd/lambda/${o.cmd}`;
                const env = { ...process.env, GOOS: "linux", GOARCH: "arm64", CGO_ENABLED: "0" };
                try {
                  execSync(cmd, { cwd: goModuleDir, stdio: process.platform === "win32" ? "pipe" : "inherit", env });
                  return true;
                } catch {
                  if (process.platform !== "win32") return false;
                  try {
                    execSync(cmd, { cwd: stagedGoDir(), stdio: "inherit", env });
                    return true;
                  } catch {
                    return false;
                  }
                }
              },
            },
          },
        }),
      }),
    { resourceGroupName: o.resourceGroupName ?? "function" },
  );
