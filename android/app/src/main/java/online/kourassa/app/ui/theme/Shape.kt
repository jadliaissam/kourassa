package online.kourassa.app.ui.theme

import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Shapes
import androidx.compose.ui.unit.dp

/**
 * The 2026-12 mobile redesign's radii: cards 18, hero cards 22, controls (buttons,
 * fields, banners) 14, icon tiles 12, inner segments 11, bottom sheets 26.
 */
object Radii {
    val Card = RoundedCornerShape(18.dp)
    val Hero = RoundedCornerShape(22.dp)
    val Control = RoundedCornerShape(14.dp)
    val Tile = RoundedCornerShape(12.dp)
    val Small = RoundedCornerShape(11.dp)
    val LogoTile = RoundedCornerShape(14.dp)
    val Sheet = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp)
    val Pill = CircleShape
}

val KourassaShapes = Shapes(
    extraSmall = RoundedCornerShape(6.dp),
    small = Radii.Small,
    medium = Radii.Control,
    large = Radii.Card,
    extraLarge = RoundedCornerShape(26.dp),
)
