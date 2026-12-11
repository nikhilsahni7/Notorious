import { getApiUrl } from "@/config/api";

interface ApiOptions extends RequestInit {
  token?: string;
}

export class ApiError extends Error {
  // `data` carries the backend error payload; the daily-limit 429 response
  // includes extra fields like notify_opt_in.
  constructor(message: string, public status: number, public data?: Record<string, unknown> & { code?: string; error?: string }) {
    super(message);
    this.name = "ApiError";
  }
}

export async function apiRequest<T = unknown>(
  endpoint: string,
  options: ApiOptions = {}
): Promise<T> {
  const { token, ...fetchOptions } = options;

  const headers: HeadersInit = {
    "Content-Type": "application/json",
    "X-Platform": "knotorious",
    ...fetchOptions.headers,
  };

  // Keep Authorization header as fallback for compatibility
  if (token) {
    (headers as Record<string, string>)["Authorization"] = `Bearer ${token}`;
  }

  const response = await fetch(getApiUrl(endpoint), {
    ...fetchOptions,
    headers,
    // SECURITY: Include credentials for httpOnly cookies
    credentials: "include",
  });

  if (!response.ok) {
    const errorData = await response.json().catch(() => ({}));

    // SECURITY: Handle token expired or platform mismatch - redirect to login
    if (
      response.status === 401 ||
      (response.status === 403 && errorData.code === "PLATFORM_MISMATCH")
    ) {
      const code = errorData.code;
      if (
        code === "TOKEN_EXPIRED" ||
        code === "TOKEN_MISSING" ||
        code === "SESSION_REVOKED" ||
        code === "PLATFORM_MISMATCH"
      ) {
        // Clear any stored data and redirect
        if (typeof window !== "undefined") {
          localStorage.removeItem("knotorious_token");
          localStorage.removeItem("knotorious_user");
          if (!window.location.pathname.startsWith("/login")) {
            window.location.href = "/login?session=expired";
          }
        }
      }
    }

    throw new ApiError(
      errorData.error || `Request failed: ${response.statusText}`,
      response.status,
      errorData
    );
  }

  // Handle 204 No Content responses (no body to parse)
  if (response.status === 204) {
    return undefined as T;
  }

  // Check if response has content before parsing
  const contentLength = response.headers.get("content-length");
  if (contentLength === "0") {
    return undefined as T;
  }

  return response.json();
}
