import React, { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountThreeScene } from '../threeHelpers';

/**
 * Refined dimensional compute sculpture: interconnected translucent modular
 * prisms and subtle depth particles anchored in the header negative space.
 */
const ComputeCubesScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const sculpture = new THREE.Group();
    sculpture.position.set(1.2, 0.2, 0);

    const primary = theme === 'dark' ? '#2DD4BF' : '#076E66';
    const secondary = theme === 'dark' ? '#4B91E2' : '#1D5AA6';

    const ambient = new THREE.AmbientLight('#ffffff', theme === 'dark' ? 0.65 : 0.9);
    const keyLight = new THREE.DirectionalLight(primary, theme === 'dark' ? 1.1 : 0.85);
    keyLight.position.set(8, 12, 10);

    const modules: { mesh: THREE.Group; basePos: THREE.Vector3; phase: number }[] = [];
    const offsets: [number, number, number, number][] = [
      [0, 0, 0, 2.8],
      [2.6, 1.4, -1.2, 1.8],
      [-2.4, -1.2, 1.0, 1.7],
      [1.8, -2.0, 1.4, 1.45],
      [-1.9, 1.9, -1.4, 1.5],
    ];

    const disposables: { dispose: () => void }[] = [];

    offsets.forEach(([x, y, z, size], idx) => {
      const boxGeo = new THREE.BoxGeometry(size, size, size);
      const edgesGeo = new THREE.EdgesGeometry(boxGeo);
      const fillMat = new THREE.MeshPhongMaterial({
        color: idx % 2 === 0 ? primary : secondary,
        transparent: true,
        opacity: theme === 'dark' ? 0.11 : 0.13,
        shininess: 60,
        depthWrite: false,
      });
      const edgeMat = new THREE.LineBasicMaterial({
        color: idx % 2 === 0 ? primary : secondary,
        transparent: true,
        opacity: theme === 'dark' ? 0.36 : 0.32,
      });

      const node = new THREE.Group();
      node.add(new THREE.Mesh(boxGeo, fillMat));
      node.add(new THREE.LineSegments(edgesGeo, edgeMat));
      const basePos = new THREE.Vector3(x, y, z);
      node.position.copy(basePos);
      sculpture.add(node);
      modules.push({ mesh: node, basePos, phase: idx * 1.1 });
      disposables.push(boxGeo, edgesGeo, fillMat, edgeMat);
    });

    // Subtle depth particle cluster around the sculpture
    const pCount = quality === 'low' ? 20 : 38;
    const pPos = new Float32Array(pCount * 3);
    for (let i = 0; i < pCount; i++) {
      pPos[i * 3] = (Math.random() - 0.5) * 11;
      pPos[i * 3 + 1] = (Math.random() - 0.5) * 8;
      pPos[i * 3 + 2] = (Math.random() - 0.5) * 7;
    }
    const pGeo = new THREE.BufferGeometry();
    pGeo.setAttribute('position', new THREE.BufferAttribute(pPos, 3));
    const pMat = new THREE.PointsMaterial({
      color: primary,
      size: 0.14,
      transparent: true,
      opacity: theme === 'dark' ? 0.45 : 0.35,
      depthWrite: false,
    });
    const particles = new THREE.Points(pGeo, pMat);
    sculpture.add(particles);
    disposables.push(pGeo, pMat);

    let mounted = false;
    return mountThreeScene(
      el,
      { fov: 40, cameraZ: 18 },
      (ctx, elapsed) => {
        if (!mounted) {
          ctx.scene.add(ambient);
          ctx.scene.add(keyLight);
          ctx.scene.add(sculpture);
          mounted = true;
        }
        sculpture.rotation.y = elapsed * 0.16 + ctx.pointer.x * 0.35;
        sculpture.rotation.x = Math.sin(elapsed * 0.25) * 0.12 + ctx.pointer.y * 0.2;
        for (const m of modules) {
          m.mesh.position.y = m.basePos.y + Math.sin(elapsed * 0.8 + m.phase) * 0.22;
          m.mesh.rotation.x = elapsed * 0.12 + m.phase * 0.25;
        }
      },
      () => {
        for (const d of disposables) d.dispose();
      },
    );
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default ComputeCubesScene;
