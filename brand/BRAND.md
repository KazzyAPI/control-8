# Control 8

The mark is one square, sheared. The top edge slides right by three tenths of the side. The top and the bottom stay level.

The wordmark is Control 8, set in IBM Plex Sans Medium. The 8 is the figure from that font.

## Lockups

| File | Use |
| --- | --- |
| `mark.svg` | The mark alone. `currentColor`. |
| `lockup.svg` | Mark and the name. Headers, signatures. |
| `lockup-stacked.svg` | Mark above the name. |
| `app-icon.svg` | Rack field, record mark. |
| `avatar.svg` | The same, in a circle. |

Rasters are in `png/`. `png/preview.png` is the sheet.

The outlines are in the SVG. The font file is not in the repo. `build.py` regenerates everything when the font is passed in.

## Color

| Name | Hex | Where |
| --- | --- | --- |
| Rack | `#141A21` | The mark, the word, the icon field. |
| Record | `#F4F1EA` | Light ground, and the mark when the field is Rack. |
| Chassis | `#5E6A76` | Secondary type in brand material. |

On a light ground, use Rack. On a dark ground, use Record. The mark is one color.

Lamp `#E2A322` is the product's grant color. It is not part of the logo.

## Space and size

Leave clear space of at least the shear around the mark. The shear is three tenths of the side.

The mark holds from 16px. Do not set the name below a 14px cap height.

## Do not

- Straighten the shear, stand the mark on a corner, or round it.
- Draw a numeral, a wheel, or a shield in place of the mark.
- Add a second color, a gradient, or an outline.
- Set the name in another typeface.
- Lock it up with the Kubernetes wheel.
