import { AppWindow, Download, GitBranch, Globe } from "lucide-react";
import home from "./launch-art/home.svg";
import pi from "./launch-art/pi.svg";
import nginx from "./launch-art/nginx.svg";
import cert from "./launch-art/cert.svg";
import flux from "./launch-art/flux.svg";
import vm from "./launch-art/vm.svg";
import long from "./launch-art/long.svg";
import "./app-icon.css";

const marks = new Map(
  Object.entries({
    "home-assistant": home,
    pihole: pi,
    nginx,
    "cert-manager": cert,
    flux,
    kubevirt: vm,
    longhorn: long,
  }),
);
export function AppIcon({ id }: { id: string }) {
  const src = marks.get(id);
  const Symbol =
    id === "cdi"
      ? Download
      : id === "flux-sources"
        ? GitBranch
        : id === "link"
          ? Globe
          : AppWindow;
  return (
    <span aria-hidden="true" className="app-emblem" data-icon={id}>
      {src ? <img src={src} alt="" /> : <Symbol />}
    </span>
  );
}
