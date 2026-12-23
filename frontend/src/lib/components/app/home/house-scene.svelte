<script lang="ts">
	/**
	 * The landscape behind the Left to live: the house at night in the dark theme, at sunset in the light one.
	 * `compact` frames the house alone, under the figures, for a narrow card.
	 */
	let { compact = false }: { compact?: boolean } = $props();

	const STARS = [
		[-820, 26, 1.4],
		[-560, 18, 1.8],
		[-330, 30, 1.2],
		[-90, 16, 1.5],
		[110, 28, 1.3],
		[250, 70, 1.2],
		[330, 40, 1.6],
		[420, 92, 1.3],
		[478, 34, 2],
		[505, 120, 1.3],
		[640, 46, 1.5],
		[690, 96, 1.2],
		[700, 28, 1.3],
		[905, 92, 1.7],
		[945, 118, 1.2],
		[975, 96, 1.4]
	];
	const moon = $derived(compact ? { x: 935, y: 96, r: 24 } : { x: 575, y: 98, r: 34 });
</script>

{#snippet pine(x: number, y: number, scale: number)}
	<g transform="translate({x} {y}) scale({scale})" class="tree">
		<path d="M-4 0V-14H4V0Z M0-78 18-44H10L23-14H-23L-10-44H-18Z" />
	</g>
{/snippet}
{#snippet pane(x: number)}
	<rect {x} y="176" width="30" height="30" rx="2" class="window" />
	<path d="M{x + 15} 176v30M{x} 191h30" class="frame" />
{/snippet}

<!-- framed on the house and sized by the height, so no width cuts it; the hills run on to the left -->
<svg
	viewBox={compact ? '650 40 350 260' : '600 0 400 300'}
	preserveAspectRatio="xMaxYMax meet"
	class="scene absolute inset-0 size-full"
	aria-hidden="true"
>
	<rect x="-5000" y="-600" width="6000" height="900" class="sky" />
	{#if !compact}
		<g class="stars">
			{#each STARS as [x, y, r] (x)}<circle cx={x} cy={y} {r} />{/each}
		</g>
	{/if}
	<path
		d="M-5000 200C-4300 150-3600 230-2900 190S-1900 150-1500 186S-540 226-300 196S160 200 380 176S800 128 1000 150V300H-5000Z"
		class="horizon"
	/>
	<circle cx={moon.x} cy={moon.y} r={moon.r} class="moon" />
	<path
		d="M-5000 240C-4300 214-3600 262-2900 236S-1900 216-1500 240S-400 252-300 252S-80 255 60 234S330 226 480 208S800 156 1000 194V300H-5000Z"
		class="hill"
	/>
	{@render pine(655, 222, 0.8)}
	{@render pine(692, 226, 1.1)}
	{@render pine(930, 222, 1.2)}
	{@render pine(968, 224, 0.85)}
	<path d="M836 122V76H853V136Z" class="roof-shade" />
	<rect x="728" y="150" width="138" height="92" class="wall" />
	<rect x="728" y="150" width="138" height="11" class="wall-shade" />
	<path d="M712 154 797 86 882 154Z" class="roof" />
	<path d="M712 154 797 86 804 92 727 154Z" class="roof-shade" />
	<circle cx="797" cy="128" r="9" class="window" />
	{@render pane(742)}
	{@render pane(822)}
	<path d="M784 244V186H810V244Z" class="door" />
	<circle cx="805" cy="216" r="2" class="window" />
	<path
		d="M-5000 284C-4300 270-3600 296-2900 282S-1900 274-1500 286S-400 292-300 292S-90 296 40 284S400 272 570 252S850 226 1000 242V300H-5000Z"
		class="ground"
	/>
	<path d="M784 239H810L838 300H742Z" class="path" />
</svg>

<style>
	.scene {
		--sky: #f6cf9c;
		--horizon: #fae3ba;
		--moon: #fff4d2;
		--stars: transparent;
		--hill: #7fb08c;
		--ground: #3f7d5b;
		--tree: #1f4d37;
		--wall: #fff6e6;
		--wall-shade: #ecdcc4;
		--roof: #c4574a;
		--roof-shade: #a8463d;
		--door: #a8463d;
		--window: #ffd05c;
	}
	:global(.dark) .scene {
		--sky: #0d2a1f;
		--horizon: #143a2b;
		--moon: #f1ead0;
		--stars: #cfe8d8;
		--hill: #1d5a3f;
		--ground: #123f2c;
		--tree: #082016;
		--wall: #e2dccb;
		--wall-shade: #bdb5a2;
		--roof: #b9574b;
		--roof-shade: #944339;
		--door: #7d3a32;
		--window: #ffcf66;
	}
	.sky {
		fill: var(--sky);
	}
	.horizon {
		fill: var(--horizon);
	}
	.moon {
		fill: var(--moon);
	}
	.stars {
		fill: var(--stars);
	}
	.hill {
		fill: var(--hill);
	}
	.ground {
		fill: var(--ground);
	}
	.tree {
		fill: var(--tree);
	}
	.wall {
		fill: var(--wall);
	}
	.wall-shade {
		fill: var(--wall-shade);
	}
	.roof {
		fill: var(--roof);
	}
	.roof-shade {
		fill: var(--roof-shade);
	}
	.door {
		fill: var(--door);
	}
	.window {
		fill: var(--window);
	}
	.frame {
		fill: none;
		stroke: var(--door);
		stroke-width: 2.5;
	}
	.path {
		fill: var(--window);
		opacity: 0.22;
	}
</style>
