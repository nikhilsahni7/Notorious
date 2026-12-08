import { API_CONFIG } from "@/config/api";
import { apiRequest } from "@/lib/api-client";
import {
  Person,
  RefineRequest,
  RefineResponse,
  SearchOperator,
} from "@/types/person";

export interface SearchRequest {
  progressive?: boolean;
  query: string;
  fields: string[];
  and_or: SearchOperator;
  size: number;
  from: number;
}

export interface LinkedProgress {
  search_id: string;
  state: "running" | "paused" | "complete" | "failed";
  stage: number;
  counts: number[];
}

export interface SearchResponse extends Partial<LinkedProgress> {
  partial?: boolean;
  total: number;
  results: Person[];
  took_ms: number;
  searches_used_today?: number;
  daily_search_limit?: number;
  searches_remaining?: number;
  is_duplicate?: boolean;
}

export interface SearchHistoryItem {
  id: string;
  user_id: string;
  query: string;
  total_results: number;
  top_results: Person[];
  searched_at: string;
}

export const searchService = {
  discardLinked(id: string, token: string, reason: "reset" | "replaced", signal?: AbortSignal) {
    return apiRequest<void>(API_CONFIG.ENDPOINTS.SEARCH.BASE + "/sessions/" + encodeURIComponent(id) + "?reason=" + reason, {method: "DELETE", token, signal});
  },

  linkedPage(id: string, page: number, size: number, token: string, resume = false, signal?: AbortSignal) {
    const path = API_CONFIG.ENDPOINTS.SEARCH.BASE + "/sessions/" + encodeURIComponent(id);
    return apiRequest<SearchResponse & LinkedProgress>(path + (resume ? "/continue" : "") +
      `?from=${(page - 1) * size}&size=${size}`, {method: resume ? "POST" : "GET", token, signal});
  },

  search: async (
    data: SearchRequest,
    token: string,
    signal?: AbortSignal
  ): Promise<SearchResponse> => {
    return apiRequest(API_CONFIG.ENDPOINTS.SEARCH.BASE, {
      method: "POST",
      body: JSON.stringify(data),
      token,
      signal,
    });
  },

  performSearch: async (
    data: SearchRequest,
    token: string
  ): Promise<SearchResponse> => {
    return apiRequest(API_CONFIG.ENDPOINTS.SEARCH.BASE, {
      method: "POST",
      body: JSON.stringify(data),
      token,
    });
  },

  refineSearch: async (
    data: RefineRequest,
    token: string
  ): Promise<RefineResponse> => {
    return apiRequest(`${API_CONFIG.ENDPOINTS.SEARCH.BASE}/refine`, {
      method: "POST",
      body: JSON.stringify(data),
      token,
    });
  },

  suggest: async (query: string, token: string): Promise<SearchResponse> => {
    return apiRequest(
      `${API_CONFIG.ENDPOINTS.SEARCH.SUGGEST}?q=${encodeURIComponent(query)}`,
      {
        method: "GET",
        token,
      }
    );
  },

  getHistory: async (token: string): Promise<SearchHistoryItem[]> => {
    return apiRequest(API_CONFIG.ENDPOINTS.USER.SEARCH_HISTORY, {
      method: "GET",
      token,
    });
  },
};
