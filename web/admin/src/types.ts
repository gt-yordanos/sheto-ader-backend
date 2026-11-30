export type Role = "super_admin" | "finance" | "support";

export interface SessionTokens {
  access_token: string;
  refresh_token: string;
  token_type: string;
  admin_id: string;
  role: Role;
  expires_at: string;
  refresh_expires_at: string;
}

export interface Admin {
  id: string;
  phone: string;
  name: string;
  role: Role;
  status: string;
  totp_enabled: boolean;
}

export interface ApiErrorShape {
  code: string;
  message: string;
  details?: Record<string, unknown>;
  request_id: string;
  status: number;
}

export interface ListResponse<T> {
  items: T[];
  next_cursor?: string;
}
