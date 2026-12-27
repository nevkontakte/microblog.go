# Test files of internal/pillow

Pillow 9.5.0 (the version of the original) made each file, with this script. The script
also prints the values that the tests expect. Run it as `python gen.py <this directory>`.

```python
# Makes the fixtures of internal/pillow/testdata and prints what Pillow gives for them.
# Run: python gen.py <testdata directory>
import io, struct, sys, zlib
import PIL
from PIL import Image, ImageOps, PngImagePlugin

out = sys.argv[1]

def save(name, data):
    open(f"{out}/{name}", "wb").write(data)

def encode(im, fmt, **kw):
    b = io.BytesIO()
    im.save(b, fmt, **kw)
    return b.getvalue()

print("Pillow", PIL.__version__)

# Open: 3x2 pixels of one color in each format. The channels differ, so that a swap shows.
rgb = Image.new("RGB", (3, 2), (200, 120, 40))
bits = Image.new("1", (3, 2), 1)
clear = Image.new("RGBA", (3, 2), (10, 20, 30, 0))
for name, data in {
    "color.png": encode(rgb, "PNG"),
    "color.jpg": encode(rgb, "JPEG", quality=100),
    "color.gif": encode(rgb, "GIF"),
    "color.bmp": encode(rgb, "BMP"),
    "color.tif": encode(rgb, "TIFF"),
    "color.webp": encode(rgb, "WEBP", lossless=True),
    "transparent.webp": encode(clear, "WEBP", lossless=True, exact=True),
    "bilevel.png": encode(bits, "PNG"),
    "bilevel.tif": encode(bits, "TIFF"),
    "bilevel_trns.png": encode(bits, "PNG", transparency=0),
}.items():
    save(name, data)
    im = Image.open(io.BytesIO(data))
    print(name, im.format, im.size, im.mode, im.convert("RGBA").getpixel((0, 0)))

# The pixel limit: a PNG header of 178956971 x 1 pixels.
def chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

save("too_large.png", b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 178956971, 1, 8, 0, 0, 0, 0))
     + chunk(b"IDAT", zlib.compress(b"\0")) + chunk(b"IEND", b""))
try:
    Image.open(f"{out}/too_large.png")
    print("too_large.png opens")
except Exception as e:
    print("too_large.png", type(e).__name__, e)

# EXIF orientation.
def exif(o):
    e = Image.Exif()
    e[0x112] = o
    return e.tobytes()

def info(add):
    p = PngImagePlugin.PngInfo()
    add(p)
    return p

xmp = '<x:xmpmeta><rdf:Description tiff:Orientation="8"/></x:xmpmeta>'
for name, data in {
    "exif6.jpg": encode(rgb, "JPEG", exif=exif(6)),
    "exif3.png": encode(rgb, "PNG", exif=exif(3)),
    "xmp8.png": encode(rgb, "PNG", pnginfo=info(lambda p: p.add_itxt("XML:com.adobe.xmp", xmp))),
    "exif7.webp": encode(rgb, "WEBP", exif=exif(7)),
}.items():
    save(name, data)
    print(name, "orientation", Image.open(io.BytesIO(data)).getexif().get(0x112, 1))
for name in ("color.png", "color.jpg"):
    print(name, "orientation", Image.open(f"{out}/{name}").getexif().get(0x112, 1))

# Transpose: a 3x2 gray image with the pixels 1 to 6.
small = Image.new("L", (3, 2))
small.putdata([1, 2, 3, 4, 5, 6])
for o in range(0, 10):
    im = small.copy()
    im.getexif()[0x112] = o
    t = ImageOps.exif_transpose(im)
    print("transpose", o, t.size, list(t.getdata()))

# Thumbnail sizes.
for w, h, side in [(100, 80, 100), (80, 100, 100), (900, 600, 740), (600, 900, 740), (100, 30, 7),
                   (30, 100, 7), (100, 37, 10), (37, 100, 10), (1000, 1, 10), (1, 1000, 10),
                   (101, 101, 100), (300, 200, 100), (200, 133, 100), (133, 200, 100), (100, 45, 10)]:
    for mode in ("L",):
        im = Image.new(mode, (w, h))
        im.thumbnail((side, side))
        print("thumbnail", (w, h), side, im.size)

# Thumbnail of a bilevel image: it takes the nearest pixel.
stripes = Image.new("1", (10, 7))
stripes.putdata([255 if (x * x + y) % 3 == 0 else 0 for y in range(7) for x in range(10)])
save("stripes.png", encode(stripes, "PNG"))
stripes.thumbnail((4, 4))
print("stripes", stripes.size, list(stripes.getdata()))
```
