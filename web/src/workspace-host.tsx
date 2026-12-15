import * as table from "./resource-table";
import * as requests from "./use-data";
import * as model from "./model";
import * as presentation from "./table-presentation";
import * as toolbar from "./vm-toolbar";
import * as deletion from "./vm-delete";
import * as operations from "./vm-operations";
import * as routes from "./vm-route";
import * as addresses from "./vm-addresses";
import * as tasks from "./vm-tasks";
import * as catalog from "./catalog";
import * as favourites from "./inventory-favourites";
import * as react from "react";
import * as dom from "react-dom";
import * as jsx from "react/jsx-runtime";
import * as components from "./components";
import * as access from "./access";
import * as visited from "./visited-resource";
import * as profile from "./desk-profile";
import * as preferences from "./preference-key";

import { deskRequest } from "./desk-profile";
import type { WorkspaceList } from "./api/generated";

function signedAsset(id: string, hash: string, ext: string): Asset {
  if (!/^[0-9a-f]{96}$/.test(hash)) throw Error("Invalid integrity digest");
  const bytes = hash.match(/../g)!.map((x) => parseInt(x, 16));
  return {
    path: "/workspace-assets/" + id + "/" + hash + "." + ext,
    integrity: "sha384-" + btoa(String.fromCharCode(...bytes)),
    bytes: 0,
  };
}

type Asset = { path: string; integrity: string; bytes: number };
type Workspace = {
  id: string;
  name: string;
  host: number;
  component: string;
  version: string;
  js: Asset;
  css?: Asset;
};
declare const __WORKSPACES__: Record<string, Workspace>;
export const workspaces = __WORKSPACES__;
const loaded = new Map<string, Promise<Record<string, unknown>>>();
const host = Object.freeze({
  table,
  requests,
  model,
  presentation,
  toolbar,
  deletion,
  operations,
  routes,
  addresses,
  tasks,
  catalog,
  favourites,
  react,
  dom,
  jsx,
  components,
  access,
  visited,
  profile,
  preferences,
});

function asset(a: Asset, css: boolean) {
  return new Promise<void>((resolve, reject) => {
    const el = document.createElement(css ? "link" : "script");
    el.integrity = a.integrity;
    el.crossOrigin = "anonymous";
    if (el instanceof HTMLLinkElement) {
      el.rel = "stylesheet";
      el.href = a.path;
    } else el.src = a.path;
    el.onload = () => resolve();
    el.onerror = () => {
      el.remove();
      reject(Error("Workspace file unavailable"));
    };
    document.head.append(el);
  });
}
async function load(id: string) {
  if (!Object.hasOwn(workspaces, id)) throw Error("Unknown workspace");
  const spec = workspaces[id];
  if (spec.id !== id || spec.host !== 2) throw Error("Incompatible workspace");
  if (!Object.hasOwn(window, "ClusterDeskHost"))
    Object.defineProperty(window, "ClusterDeskHost", { value: host });
  const list = await deskRequest<WorkspaceList>("workspaces");
  const entry = list.items.find((x) => x.id === id);
  if (!entry || !["installed", "bundled"].includes(entry.state))
    throw Error("Unavailable workspace");
  const external = entry.state === "installed";
  const js = external ? signedAsset(id, entry.script, "js") : spec.js;
  const css = external
    ? entry.style
      ? signedAsset(id, entry.style, "css")
      : undefined
    : spec.css;
  await Promise.all([asset(js, false), css && asset(css, true)]);
  const exports = (
    window as unknown as Record<string, Record<string, unknown>>
  )[spec.name];
  if (typeof exports?.[spec.component] !== "function")
    throw Error("Invalid workspace");
  return exports;
}
export function workspace<T extends object>(
  id: string,
  label: string,
  component: string,
) {
  return react.lazy(async () => {
    try {
      if (!loaded.has(id)) loaded.set(id, load(id));
      const mod = await loaded.get(id);
      if (typeof mod?.[component] !== "function")
        throw Error("Missing component");
      return { default: mod[component] as react.ComponentType<T> };
    } catch {
      return {
        default: () => (
          <section role="alert">
            <h2>{label} workspace unavailable</h2>
            <p>
              Check the workspace in Marketplace → Infrastructure and reload. No
              controller changes were made.
            </p>
            <button onClick={() => location.reload()}>Reload</button>
          </section>
        ),
      };
    }
  });
}
