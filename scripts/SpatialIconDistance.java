import java.awt.image.BufferedImage;
import java.nio.file.Path;
import javax.imageio.ImageIO;
import org.byted.idea.spatial.common.utils.SdfGenerator;

/** Runs the manual-layer exporter from the separately installed PICO Spatial Plugin. */
class SpatialIconDistance {
    public static void main(String[] args) throws Exception {
        Path directory = Path.of(args[0]);
        for (int layer = 0; layer < 3; layer++) {
            BufferedImage image = ImageIO.read(directory.resolve("icon_3d_layer_" + layer + ".png").toFile());
            int size = 1024;
            if (image.getWidth() != size || image.getHeight() != size) {
                throw new IllegalArgumentException("Each PICO layer must be 1024 pixels square");
            }
            int[] pixels = image.getRGB(0, 0, size, size, null, 0, size);
            byte[] rgba = new byte[pixels.length * 4];
            for (int i = 0; i < pixels.length; i++) {
                int argb = pixels[i];
                rgba[4 * i] = (byte) (argb >> 16);
                rgba[4 * i + 1] = (byte) (argb >> 8);
                rgba[4 * i + 2] = (byte) argb;
                rgba[4 * i + 3] = (byte) (argb >> 24);
            }
            byte[] field = new byte[rgba.length];
            SdfGenerator.INSTANCE.generateRaw(rgba, field, size, size,
                    32f, 0f, 0f, SdfGenerator.RGBFillMode.Distance, 200);
            for (int i = 0; i < pixels.length; i++) {
                int value = Byte.toUnsignedInt(field[4 * i + 3]);
                pixels[i] = value * 0x01010101;
            }
            BufferedImage result = new BufferedImage(size, size, BufferedImage.TYPE_4BYTE_ABGR);
            result.setRGB(0, 0, size, size, pixels, 0, size);
            ImageIO.write(result, "png", directory.resolve("icon_3d_sdf_" + layer + ".png").toFile());
        }
    }
}
