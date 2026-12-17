import { ArrowRight, ChevronRight } from "lucide-react";
import { marketURL } from "./market-navigation";
import "./market-showcase.css";

export function MarketShowcase({
  browse,
}: {
  browse: (view: "infrastructure" | "applications") => void;
}) {
  return (
    <div className="market-showcase">
      <div className="market-features">
        <a
          href={marketURL({
            guided: "1",
            category: "Home automation",
            search: "",
            package: "",
            kind: "",
            digest: "",
          })}
          className="market-feature"
        >
          <span>Smart home</span>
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
    </div>
  );
}
