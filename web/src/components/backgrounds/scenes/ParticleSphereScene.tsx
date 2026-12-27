import React, { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountThreeScene } from '../threeHelpers';

const ParticleSphereScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const count = quality === 'low' ? 480 : 960;
    const radius = 8.4;
    const positions = new Float32Array(count * 3);
    const basePositions = new Float32Array(count * 3);
    const colors = new Float32Array(count * 3);

    const c1 = new THREE.Color(theme === 'dark' ? '#2DD4BF' : '#076E66');
    const c2 = new THREE.Color(theme === 'dark' ? '#4B91E2' : '#1D5AA6');

    const goldenAngle = Math.PI * (3 - Math.sqrt(5));
    for (let i = 0; i < count; i++) {
      const y = 1 - (i / (count - 1)) * 2;
      const r = Math.sqrt(Math.max(0, 1 - y * y));
      const theta = goldenAngle * i;
      const x = Math.cos(theta) * r * radius;
      const z = Math.sin(theta) * r * radius;
      const py = y * radius;

      basePositions[i * 3] = x;
      basePositions[i * 3 + 1] = py;
      basePositions[i * 3 + 2] = z;

      positions[i * 3] = x;
      positions[i * 3 + 1] = py;
      positions[i * 3 + 2] = z;

      const mixed = c1.clone().lerp(c2, (y + 1) * 0.5);
      colors[i * 3] = mixed.r;
      colors[i * 3 + 1] = mixed.g;
      colors[i * 3 + 2] = mixed.b;
    }

    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
    geometry.setAttribute('color', new THREE.BufferAttribute(colors, 3));

    const material = new THREE.PointsMaterial({
      size: theme === 'dark' ? 0.2 : 0.22,
      vertexColors: true,
      transparent: true,
      opacity: theme === 'dark' ? 0.62 : 0.44,
      blending: theme === 'dark' ? THREE.AdditiveBlending : THREE.NormalBlending,
      depthWrite: false,
    });

    const points = new THREE.Points(geometry, material);
    points.position.set(1.8, 0.2, 0);

    let mounted = false;
    return mountThreeScene(el, { fov: 44, cameraZ: 28 }, (ctx, elapsed) => {
      if (!mounted) {
        ctx.scene.add(points);
        mounted = true;
      }
      const posAttr = geometry.getAttribute('position') as THREE.BufferAttribute;
      const arr = posAttr.array as Float32Array;
      const breath = Math.sin(elapsed * 0.75) * 0.04;
      for (let i = 0; i < count; i++) {
        const idx = i * 3;
        const scale = 1 + breath * Math.sin(elapsed * 1.1 + i * 0.025);
        arr[idx] = (basePositions[idx] ?? 0) * scale;
        arr[idx + 1] = (basePositions[idx + 1] ?? 0) * scale;
        arr[idx + 2] = (basePositions[idx + 2] ?? 0) * scale;
      }
      posAttr.needsUpdate = true;

      points.rotation.y = elapsed * 0.14 + ctx.pointer.x * 0.35;
      points.rotation.x = Math.sin(elapsed * 0.2) * 0.1 + ctx.pointer.y * 0.22;
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default ParticleSphereScene;
