/*
 * This file is part of RB.
 *
 * Copyright (C) 2026 XIAPROJECTS SRL
 *
 * Licensed under the GNU Affero General Public License, version 3.
 *
 * magswing_vectors.c: writes magswing_vectors.json, what RB02_Compass_Swing() of the RB-11
 * firmware answers for a set of swings. common/magswing_test.go holds the Go port against it.
 *
 *   R=../../../rb-remote-sensor/components/rs_core
 *   cc -I $R/include magswing_vectors.c $R/src/RB02_Compass.c -lm -o /tmp/v && /tmp/v > magswing_vectors.json
 *
 * Made from rb-remote-sensor 891881c. Exact fields, so the centre the firmware also measures
 * stays where the calibration has it; the pointing is up to 6 degrees off.
 */
#include "RB02_Compass.h"
#include <math.h>
#include <stdio.h>

#define D (M_PI / 180)

int main(void)
{
    static const float skews[5] = {0, 20, -20, 40, -40};
    static const unsigned sets[3] = {0xF, 0x3, 0x7};
    static const float aim[4] = {3, -6, 1, 4}, pitch[4] = {11, 12, 10, 13}, roll[4] = {-3, 0, 4, 2};
    RB02_CompassCal cal = {.offset = {12, -30, 5}, .scale = {44, 52, 38}, .valid = true};
    printf("[\n");
    for (int i = 0; i < 24 + 3; i++)
    {
        /* the last three: a mirrored chip, a left turn, a field that fits nothing */
        int mounting = i < 24 ? i : i == 24 ? 24 + 5 : 5;
        float m[3][3], skew = skews[i % 5];
        RB02_Compass_MountMatrixSkew(mounting, skew, m);
        RB02_CompassSwingPoint p[4] = {0};
        for (int k = 0; k < 4; k++)
        {
            double h = (90.0 * k + aim[k]) * D, th = pitch[k] * D, ph = roll[k] * D;
            if (i == 26 && k == 2)
                h += 120 * D;
            double n = cos(60 * D) * cos(h), e = -cos(60 * D) * sin(h), d = sin(60 * D);
            double x = n * cos(th) - d * sin(th), z = n * sin(th) + d * cos(th);
            double b[3] = {x, e * cos(ph) + z * sin(ph), -e * sin(ph) + z * cos(ph)};
            for (int c = 0; c < 3; c++)
                p[k].raw[c] = cal.offset[c] + cal.scale[c] * (float)(m[0][c] * b[0] + m[1][c] * b[1] + m[2][c] * b[2]);
            p[k].pitch = pitch[k];
            p[k].roll = roll[k];
            p[k].gyro = RB02_Compass_NormalizeDeg((i == 25 ? -90.0f : 90.0f) * k + 300);
            p[k].taken = i >= 24 || (sets[i % 3] >> k & 1);
        }
        RB02_CompassSwingResult r;
        RB02_CompassFitResult f = RB02_Compass_Swing(&cal, p, 60, &r);
        float o[3][3] = {{0}};
        if (f == RB02_COMPASS_FIT_OK)
            RB02_Compass_MountMatrixSkew(r.mounting, r.skewDeg, o);
        printf("{\"Fault\":\"%s\",\"Mirrored\":%s,\"Skew\":%.4f,\"Dip\":%.4f,\"Err\":%.4f,\"Mount\":[", RB02_Compass_FitName(f),
               r.mounting >= 24 ? "true" : "false", isnan(r.skewDeg) ? 0 : r.skewDeg, isnan(r.dipDeg) ? 0 : r.dipDeg,
               isnan(r.errDeg) ? 0 : r.errDeg);
        for (int a = 0; a < 3; a++)
            printf("[%.6f,%.6f,%.6f]%s", o[a][0], o[a][1], o[a][2], a < 2 ? "," : "],\"Points\":[");
        for (int k = 0; k < 4; k++)
            printf("{\"Raw\":[%.5f,%.5f,%.5f],\"Pitch\":%.1f,\"Roll\":%.1f,\"Yaw\":%.1f,\"Taken\":%s}%s", p[k].raw[0],
                   p[k].raw[1], p[k].raw[2], p[k].pitch, p[k].roll, p[k].gyro, p[k].taken ? "true" : "false",
                   k < 3 ? "," : "]}");
        printf(i < 26 ? ",\n" : "\n]\n");
    }
    return 0;
}
