const API_INTERNAL_URL = process.env.API_INTERNAL_URL ?? "http://localhost:8080";
const PROBE_TIMEOUT_MS = 3000;

export type ComponentStatus = {
  status: string;
  error?: string;
};

export type ApiStatus = {
  status: string;
  version?: string;
  components?: Record<string, ComponentStatus>;
  detail?: string;
};

function isApiStatus(value: unknown): value is ApiStatus {
  return (
    typeof value === "object" && value !== null && typeof (value as ApiStatus).status === "string"
  );
}

export async function getApiStatus(): Promise<ApiStatus> {
  try {
    const response = await fetch(`${API_INTERNAL_URL}/ready`, {
      cache: "no-store",
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });

    const payload: unknown = await response.json();

    if (!isApiStatus(payload)) {
      return {
        status: "unreachable",
        detail: "The API returned an unrecognised readiness payload.",
      };
    }
    return payload;
  } catch {
    return {
      status: "unreachable",
      detail: `No readiness response from ${API_INTERNAL_URL}. Start the backend with "docker compose up".`,
    };
  }
}
