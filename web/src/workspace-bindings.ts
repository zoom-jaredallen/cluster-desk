// This object is the version 2 host ABI shared by all signed workspaces.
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

export const host = Object.freeze({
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
