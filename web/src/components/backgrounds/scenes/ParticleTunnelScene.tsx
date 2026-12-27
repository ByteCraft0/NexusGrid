import React, { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountThreeScene } from '../threeHelpers';

const ParticleTunnelScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const count = quality === 'low' ? 420 : 900;
    const depth = 90;
    const positions = new Float32Array(count * 3);
    const colors = new Float32Array(count * 3);

    const c1 = new THREE.Color(theme === 'dark' ? '#2DD4BF' : '#066E66');
    const c2 = new THREE.Color(theme === 'dark' ? '#4B91E2' : '#1E5CA8');

    for (let i = 0; i < count; i++) {
      const angle = Math.random() * Math.PI * 2;
      const radius = 5 + Math.random() * 18;
      positions[i * 3] = Math.cos(angle) * radius;
      positions[i * 3 + 1] = Math.sin(angle) * radius;
      positions[i * 3 + 2] = (Math.random() - 0.5) * depth;

      const mix = c1.clone().lerp(c2, Math.random());
      colors[i * 3] = mix.r;
      colors[i * 3 + 1] = mix.g;
      colors[i * 3 + 2] = mix.b;
    }

    const geometry = new THREE.BufferGeometry();
    geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
    geometry.setAttribute('color', new THREE.BufferAttribute(colors, 3));

    const material = new THREE.PointsMaterial({
      size: theme === 'dark' ? 0.32 : 0.4,
      vertexColors: true,
      transparent: true,
      opacity: theme === 'dark' ? 0.65 : 0.58,
      blending: theme === 'dark' ? THREE.AdditiveBlending : THREE.NormalBlending,
      depthWrite: false,
    });

    const points = new THREE.Points(geometry, material);

    let mounted = false;
    return mountThreeScene(el, { fov: 62, cameraZ: 28 }, (ctx, elapsed, delta) => {
      if (!mounted) {
        ctx.scene.add(points);
        mounted = true;
      }

      const posAttr = geometry.getAttribute('position') as THREE.BufferAttribute;
      const arr = posAttr.array as Float32Array;
      const speed = 11;
      for (let i = 0; i < count; i++) {
        const zIdx = i * 3 + 2;
        const nextZ = (arr[zIdx] ?? 0) + speed * delta;
        arr[zIdx] = nextZ > depth * 0.5 ? -depth * 0.5 : nextZ;
      }
      posAttr.needsUpdate = true;

      points.rotation.z = elapsed * 0.06;
      ctx.camera.position.x = ctx.pointer.x * 2.4;
      ctx.camera.position.y = ctx.pointer.y * 1.8;
      ctx.camera.lookAt(0, 0, -10);
    });
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default ParticleTunnelScene;
