import { ArrowRight, ChevronRight } from "lucide-react";
import { AppIcon } from "./app-icon";
import { apps } from "./market-charts";
import { marketURL } from "./market-navigation";
import { matchesApp } from "./launch-model";
import "./market-showcase.css";

export function matchingCharts(query: string) {
  return apps.filter((a) =>
    matchesApp(
      [a.id, a.name, a.description, "Helm Cluster Desk ARM64 AMD64"],
      query,
    ),
  );
}
function target(chart: string) {
  return marketURL({
    view: "applications",
    chart,
    release: "",
    releaseUID: "",
    package: "",
    kind: "",
    digest: "",
  });
}
export function MarketShowcase({
  query,
  browse,
}: {
  query: string;
  browse: (view: "infrastructure" | "applications") => void;
}) {
  const charts = matchingCharts(query);
  return (
    <div className="market-showcase">
      {!query && (
        <div className="market-features">
          <a href={target("home-assistant")} className="market-feature">
            <span>Home Assistant</span>
            <strong>Lights on at sunset.</strong>
            <span>
              Explore home automation <ArrowRight size={17} />
            </span>
          </a>
          <div className="market-collections">
            <button
              className="market-feature"
              aria-label="Applications"
              onClick={() => browse("applications")}
            >
              <strong>
                Applications <ChevronRight size={18} />
              </strong>
              <span>Install and manage Helm apps</span>
            </button>
            <button
              className="market-feature"
              aria-label="Infrastructure"
              onClick={() => browse("infrastructure")}
            >
              <strong>
                Infrastructure <ChevronRight size={18} />
              </strong>
              <span>Check cluster controllers</span>
            </button>
          </div>
        </div>
      )}
      {!!charts.length && (
        <section aria-label="Helm charts">
          <h2>{query ? "Matching applications" : "Apps for your cluster"}</h2>
          <div className="market-shelf">
            {charts.map((a) => (
              <a key={a.id} href={target(a.id)} aria-label={"Browse " + a.name}>
                <AppIcon id={a.id} />
                <div>
                  <strong>{a.name}</strong>
                  <span>{a.description}</span>
                </div>
                <ChevronRight size={17} />
              </a>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
