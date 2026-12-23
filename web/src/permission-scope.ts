import { createContext } from "react";
import type { permissionReads } from "./permission-reads";

export const PermissionScope = createContext<ReturnType<typeof permissionReads> | null>(null);
