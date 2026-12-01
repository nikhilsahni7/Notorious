"use client";

import {
  AdminContext,
  useAdminController,
} from "@/components/admin/controller";
import { Login } from "@/components/admin/login";
import { Workspace } from "@/components/admin/workspace";

export default function AdminPage() {
  const controller = useAdminController();
  if (controller.checking)
    return <div className="screen-loading">Opening workspace…</div>;
  if (!controller.session) return <Login onLogin={controller.setSession} />;
  return (
    <AdminContext.Provider value={controller}>
      <Workspace />
    </AdminContext.Provider>
  );
}
