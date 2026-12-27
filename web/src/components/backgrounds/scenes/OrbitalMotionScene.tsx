import React, { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountThreeScene } from '../threeHelpers';

const OrbitalMotionScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const group = new THREE.Group();
    group.position.set(11, 0, 0);

    const primaryColor = theme === 'dark' ? '#2DD4BF' : '#066E66';
    const secondaryColor = theme === 'dark' ? '#4B91E2' : '#1E5CA8';

    const rings: { mesh: THREE.LineLoop; speed: number; tiltX: number; tiltY: number }[] = [];
    const ringRadii = [8, 12.5, 17];
    const segs = quality === 'low' ? 64 : 112;

    ringRadii.forEach((r, idx) => {
      const pts: THREE.Vector3[] = [];
      for (let i = 0; i < segs; i++) {
        const a = (i / segs) * Math.PI * 2;
        pts.push(new THREE.Vector3(Math.cos(a) * r, Math.sin(a) * r, 0));
      }
      const geo = new THREE.BufferGeometry().setFromPoints(pts);
      const mat = new THREE.LineBasicMaterial({
        color: idx % 2 === 0 ? primaryColor : secondaryColor,
        transparent: true,
        opacity: theme === 'dark' ? 0.28 : 0.32,
      });
      const loop = new THREE.LineLoop(geo, mat);
      loop.rotation.x = 0.5 + idx * 0.35;
      loop.rotation.y = idx * 0.55;
      group.add(loop);
      rings.push({ mesh: loop, speed: (idx % 2 === 0 ? 1 : -1) * (0.18 + idx * 0.06), tiltX: loop.rotation.x, tiltY: loop.rotation.y });
    });

    // Orbiting task nodes
    const nodes: { mesh: THREE.Mesh; radius: number; speed: number; phase: number; ringIdx: number }[] = [];
    const nodeGeo = new THREE.OctahedronGeometry(0.55, 0);
    for (let i = 0; i < (quality === 'low' ? 5 : 9); i++) {
      const ringIdx = i % ringRadii.length;
      const mat = new THREE.MeshBasicMaterial({
        color: i % 2 === 0 ? primaryColor : secondaryColor,
        wireframe: true,
        transparent: true,
        opacity: theme === 'dark' ? 0.65 : 0.62,
      });
      const mesh = new THREE.Mesh(nodeGeo, mat);
      const targetRing = rings[ringIdx];
      if (targetRing) {
        targetRing.mesh.add(mesh);
      }
      nodes.push({
        mesh,
        radius: ringRadii[ringIdx] ?? 8,
        speed: 0.32 + (i % 3) * 0.12,
        phase: (i / 9) * Math.PI * 2,
        ringIdx,
      });
    }

    let mounted = false;
    return mountThreeScene(el, { fov: 46, cameraZ: 40 }, (ctx, elapsed) => {
      if (!mounted) {
        ctx.scene.add(group);
        mounted = true;
      }
      group.rotation.y = ctx.pointer.x * 0.3;
      group.rotation.x = ctx.pointer.y * 0.2;

      rings.forEach((r) => {
        r.mesh.rotation.z = elapsed * r.speed;
      });
      nodes.forEach((n) => {
        const a = elapsed * n.speed + n.phase;
        n.mesh.position.set(Math.cos(a) * n.radius, Math.sin(a) * n.radius, 0);
        n.mesh.rotation.x = elapsed * 0.9;
        n.mesh.rotation.y = elapsed * 0.7;
      });
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default OrbitalMotionScene;
