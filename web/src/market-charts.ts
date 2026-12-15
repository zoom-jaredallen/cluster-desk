export const apps = [
  {
    id: "nginx",
    name: "NGINX",
    description: "Serve a welcome page or test a web route.",
    ports: "HTTP 80",
    image: "docker.io/library/nginx",
  },
  {
    id: "pihole",
    name: "Pi-hole",
    description: "Filter DNS queries from cluster workloads.",
    ports: "DNS 53 TCP/UDP · HTTP 80",
    image: "docker.io/pihole/pihole",
  },
  {
    id: "home-assistant",
    name: "Home Assistant",
    description: "Run home automation with manually configured devices.",
    ports: "HTTP 8123",
    image: "ghcr.io/home-assistant/home-assistant",
  },
];
export const chartNames: Record<string, string> = Object.fromEntries(
  apps.map((a) => [a.id, a.name]),
);
