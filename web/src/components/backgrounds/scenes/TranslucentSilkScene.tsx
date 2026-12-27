import React, { useEffect, useRef } from 'react';
import * as THREE from 'three';
import type { BackgroundSceneProps } from '../bgTypes';
import { mountThreeScene } from '../threeHelpers';

/**
 * Refined Settings background: soft translucent silk-like surface folds
 * in restrained teal and steel-blue tones (no dense wireframe mesh).
 */
const TranslucentSilkScene: React.FC<BackgroundSceneProps> = ({ theme, quality }) => {
  const hostRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const segX = quality === 'low' ? 22 : 34;
    const segY = quality === 'low' ? 14 : 20;

    const planeGeo = new THREE.PlaneGeometry(46, 26, segX, segY);
    const pos = planeGeo.getAttribute('position') as THREE.BufferAttribute;
    const baseZ = new Float32Array(pos.count);
    for (let i = 0; i < pos.count; i++) {
      baseZ[i] = pos.getZ(i);
    }

    const planeGeo2 = planeGeo.clone();

    const ambient = new THREE.AmbientLight('#ffffff', theme === 'dark' ? 0.55 : 0.85);
    const dirLight = new THREE.DirectionalLight(
      theme === 'dark' ? '#5EEAD4' : '#076E66',
      theme === 'dark' ? 1.15 : 0.75,
    );
    dirLight.position.set(6, 10, 12);

    const mat1 = new THREE.MeshPhongMaterial({
      color: theme === 'dark' ? '#2DD4BF' : '#076E66',
      emissive: theme === 'dark' ? '#042521' : '#054D47',
      emissiveIntensity: 0.25,
      transparent: true,
      opacity: theme === 'dark' ? 0.16 : 0.14,
      side: THREE.DoubleSide,
      shininess: 48,
      depthWrite: false,
    });

    const mat2 = new THREE.MeshPhongMaterial({
      color: theme === 'dark' ? '#4B91E2' : '#1D5AA6',
      emissive: theme === 'dark' ? '#031933' : '#0E376B',
      emissiveIntensity: 0.2,
      transparent: true,
      opacity: theme === 'dark' ? 0.13 : 0.11,
      side: THREE.DoubleSide,
      shininess: 42,
      depthWrite: false,
    });

    const mesh1 = new THREE.Mesh(planeGeo, mat1);
    mesh1.rotation.x = -Math.PI * 0.36;
    mesh1.position.set(4, -2, -3);

    const mesh2 = new THREE.Mesh(planeGeo2, mat2);
    mesh2.rotation.x = -Math.PI * 0.32;
    mesh2.position.set(6, -4, -6);

    let mounted = false;
    return mountThreeScene(
      el,
      { fov: 44, cameraZ: 24 },
      (ctx, elapsed) => {
        if (!mounted) {
          ctx.scene.add(ambient);
          ctx.scene.add(dirLight);
          ctx.scene.add(mesh1);
          ctx.scene.add(mesh2);
          mounted = true;
        }

        const p1 = planeGeo.getAttribute('position') as THREE.BufferAttribute;
        const p2 = planeGeo2.getAttribute('position') as THREE.BufferAttribute;
        for (let i = 0; i < p1.count; i++) {
          const x = p1.getX(i);
          const y = p1.getY(i);
          const z1 =
            Math.sin(x * 0.13 + elapsed * 0.52) * 1.85 +
            Math.cos(y * 0.18 + elapsed * 0.38) * 1.25;
          const z2 =
            Math.cos(x * 0.11 - elapsed * 0.44) * 1.6 +
            Math.sin(y * 0.16 + elapsed * 0.34) * 1.15;
          const bz = baseZ[i] ?? 0;
          p1.setZ(i, bz + z1);
          p2.setZ(i, bz + z2);
        }
        p1.needsUpdate = true;
        p2.needsUpdate = true;
        planeGeo.computeVertexNormals();
        planeGeo2.computeVertexNormals();

        mesh1.rotation.z = ctx.pointer.x * 0.06;
        mesh2.rotation.z = -ctx.pointer.x * 0.05;
      },
      () => {
        planeGeo.dispose();
        planeGeo2.dispose();
        mat1.dispose();
        mat2.dispose();
      },
    );
  }, [theme, quality]);

  return <div ref={hostRef} style={{ width: '100%', height: '100%' }} />;
};

export default TranslucentSilkScene;
