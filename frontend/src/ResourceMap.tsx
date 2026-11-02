import { useLayoutEffect, useRef, useState } from "react";
import { formatTime } from "./format";
import { childrenOf, type MapEdge, type MapNode, type ResourceMap as MapData } from "./mapData";

interface Props {
  map: MapData;
  now: Date;
  onSelect: (anchor: string) => void;
}

// Allows a line break after a slash and before an inner capital, so kinds like ClusterExternalSecret wrap cleanly.
function Breakable({ text }: { text: string }) {
  const parts = text.split(/(?<=\/)|(?<=[a-z])(?=[A-Z])/);
  return <>{parts.map((part, index) => <span key={index}>{index > 0 && <wbr />}{part}</span>)}</>;
}

const toneWords: Record<string, string> = { idle: "No rotation", ok: "Synced or adopted", pending: "Pending", failed: "Failing" };

function NodeCard({ node, now, onSelect }: { node: MapNode; now: Date; onSelect: (anchor: string) => void }) {
  const body = (
    <>
      <span className="node-kind"><Breakable text={node.label} /></span>
      <code className="node-name"><Breakable text={node.name} /></code>
      {node.meta && <span className="node-meta"><Breakable text={node.meta} /></span>}
      <span className="node-chip">
        {node.grade && <span className={`node-grade grade-${node.grade.toLowerCase()}`} aria-label={`Grade ${node.grade}`}>{node.grade}</span>}
        <span>{node.chip}{node.at ? ` ${formatTime(node.at, now)}` : ""}</span>
      </span>
    </>
  );
  const className = `node node-${node.kind} node-tone-${node.tone}`;
  if (node.anchor) {
    return (
      <button type="button" className={className} data-node={node.id} onClick={() => onSelect(node.anchor!)}
        aria-label={`${node.label} ${node.meta ? `${node.meta.replace(/^in /, "")}/` : ""}${node.name}. ${node.grade ? `Grade ${node.grade}. ` : ""}${node.chip}. Show this consumer.`}>
        {body}
      </button>
    );
  }
  return <div className={className} data-node={node.id}>{body}</div>;
}

interface Path { id: string; d: string; tone: string; x: number; y: number }

// Draws curved connectors between the measured node boxes.
function useConnectors(edges: MapEdge[], key: string) {
  const ref = useRef<HTMLDivElement>(null);
  const [paths, setPaths] = useState<Path[]>([]);
  const [size, setSize] = useState({ width: 0, height: 0 });

  useLayoutEffect(() => {
    const root = ref.current;
    if (!root) return;
    const measure = () => {
      const base = root.getBoundingClientRect();
      const boxes = new Map<string, DOMRect>();
      root.querySelectorAll<HTMLElement>("[data-node]").forEach((element) => boxes.set(element.dataset.node!, element.getBoundingClientRect()));
      const box = (id: string) => boxes.get(id);
      const next: Path[] = [];
      for (const edge of edges) {
        const from = box(edge.from);
        const to = box(edge.to);
        if (!from || !to) continue;
        const x1 = from.right - base.left;
        const y1 = from.top + from.height / 2 - base.top;
        const x2 = to.left - base.left;
        const y2 = to.top + to.height / 2 - base.top;
        const dx = Math.max((x2 - x1) / 2, 12);
        next.push({ id: edge.id, tone: edge.tone, x: x2, y: y2, d: `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}` });
      }
      setPaths(next);
      setSize({ width: base.width, height: base.height });
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(root);
    document.fonts?.ready.then(measure);
    return () => observer.disconnect();
  }, [key]);

  return { ref, paths, size };
}

function Graph({ map, now, onSelect }: Props) {
  const key = map.nodes.map((node) => `${node.id}:${node.tone}:${node.chip}`).join("|");
  const { ref, paths, size } = useConnectors(map.edges, key);
  return (
    <div className="map-graph" ref={ref} style={{ gridTemplateColumns: `repeat(${map.columns}, minmax(0, 1fr))`, gridTemplateRows: `repeat(${map.rows}, auto)` }}>
      <svg className="map-edges" width={size.width} height={size.height} aria-hidden="true" focusable="false">
        {paths.map((path) => (
          <g key={path.id} className={`edge edge-${path.tone}`}>
            <path d={path.d} />
            <circle cx={path.x} cy={path.y} r="3.5" />
          </g>
        ))}
      </svg>
      {map.nodes.map((node) => (
        <div key={node.id} className="map-cell" style={{ gridColumn: node.column + 1, gridRow: `${node.row + 1} / span ${node.span}` }}>
          <NodeCard node={node} now={now} onSelect={onSelect} />
        </div>
      ))}
    </div>
  );
}

function Tree({ map, now, onSelect }: Props) {
  const tone = new Map(map.edges.map((edge) => [edge.to, edge.tone]));
  const branch = (node: MapNode) => {
    const children = childrenOf(map, node.id);
    return (
      <li key={node.id} className={`edge-${tone.get(node.id) ?? "idle"}`}>
        <NodeCard node={node} now={now} onSelect={onSelect} />
        {children.length > 0 && <ul>{children.map(branch)}</ul>}
      </li>
    );
  };
  const root = map.nodes.find((node) => !node.parent);
  return root ? <ul className="map-tree">{branch(root)}</ul> : null;
}

export function ResourceMap(props: Props) {
  const { map } = props;
  const tones = [...new Set(map.edges.map((edge) => edge.tone))];
  return (
    <>
      <div className="map">
        <Graph {...props} />
        <Tree {...props} />
      </div>
      <ul className="map-legend" aria-hidden="true">
        {(["ok", "pending", "failed", "idle"] as const).filter((tone) => tones.includes(tone)).map((tone) => (
          <li key={tone}><svg width="28" height="8"><line className={`legend-line edge-${tone}`} x1="1" y1="4" x2="27" y2="4" /></svg>{toneWords[tone]}</li>
        ))}
      </ul>
      <div className="sr-only">
        <p>Connections, from the remote key to each workload:</p>
        <ul>{map.edges.map((edge) => <li key={edge.id}>{edge.label}</li>)}</ul>
      </div>
    </>
  );
}
