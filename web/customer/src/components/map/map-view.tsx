"use client";

import "leaflet/dist/leaflet.css";
import L from "leaflet";
import { useEffect, useMemo } from "react";
import { Circle, MapContainer, Marker, Polyline, TileLayer, Tooltip, useMap, useMapEvents } from "react-leaflet";

export type MapMarker = {
  id: string;
  lat: number;
  lng: number;
  kind: "pin" | "dot" | "emoji";
  color?: string;
  emoji?: string;
  label?: string;
  moving?: boolean;
};

export type MapCircle = { id: string; lat: number; lng: number; radius: number; color?: string };

export type MapViewProps = {
  center: [number, number];
  zoom?: number;
  markers?: MapMarker[];
  circles?: MapCircle[];
  line?: [number, number][];
  fitTo?: [number, number][];
  onPick?: (lat: number, lng: number) => void;
  className?: string;
};

function iconFor(m: MapMarker): L.DivIcon {
  const color = m.color ?? "var(--primary)";
  const cls = m.moving ? "sq-moving" : "";
  switch (m.kind) {
    case "emoji":
      return L.divIcon({ className: cls, html: `<div class="sq-pin-emoji">${m.emoji ?? "📍"}</div>`, iconSize: [36, 36], iconAnchor: [18, 18] });
    case "dot":
      return L.divIcon({ className: cls, html: `<div class="sq-pin-dot" style="--pin:${color}"></div>`, iconSize: [18, 18], iconAnchor: [9, 9] });
    default:
      return L.divIcon({ className: cls, html: `<div class="sq-pin" style="--pin:${color}"></div>`, iconSize: [26, 26], iconAnchor: [13, 32] });
  }
}

function ClickToPick({ onPick }: { onPick?: (lat: number, lng: number) => void }) {
  useMapEvents({
    click(e) {
      onPick?.(e.latlng.lat, e.latlng.lng);
    },
  });
  return null;
}

function Recenter({ center, zoom, fitTo }: { center: [number, number]; zoom: number; fitTo?: [number, number][] }) {
  const map = useMap();
  const fitKey = fitTo?.map((p) => p.join(",")).join(";");
  useEffect(() => {
    if (fitTo && fitTo.length >= 2) {
      map.fitBounds(L.latLngBounds(fitTo), { padding: [48, 48], maxZoom: 16, animate: false });
    } else {
      map.setView(center, zoom, { animate: false }); // an animation can outlive the map (strict mode remount) and throw
    }
    // fitKey stands in for fitTo's contents
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [map, center[0], center[1], zoom, fitKey]);
  return null;
}

export default function MapView({ center, zoom = 13, markers = [], circles = [], line, fitTo, onPick, className }: MapViewProps) {
  const icons = useMemo(() => new Map(markers.map((m) => [m.id, iconFor(m)])), [markers]);
  return (
    <MapContainer center={center} zoom={zoom} scrollWheelZoom className={className} style={{ height: "100%", width: "100%" }}>
      <TileLayer
        attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
        url="https://tile.openstreetmap.org/{z}/{x}/{y}.png"
      />
      {circles.map((c) => (
        <Circle
          key={c.id}
          center={[c.lat, c.lng]}
          radius={c.radius}
          pathOptions={{ color: c.color ?? "#6d4cff", weight: 1.5, fillOpacity: 0.07, dashArray: "6 6" }}
        />
      ))}
      {line && line.length > 1 && <Polyline positions={line} pathOptions={{ color: "#6d4cff", weight: 3, dashArray: "2 8", lineCap: "round" }} />}
      {markers.map((m) => (
        <Marker key={m.id} position={[m.lat, m.lng]} icon={icons.get(m.id)}>
          {m.label && <Tooltip direction="top" offset={[0, -24]}>{m.label}</Tooltip>}
        </Marker>
      ))}
      <ClickToPick onPick={onPick} />
      <Recenter center={center} zoom={zoom} fitTo={fitTo} />
    </MapContainer>
  );
}
