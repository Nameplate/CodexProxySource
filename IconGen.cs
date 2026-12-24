using System;
using System.IO;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;

class IconGen
{
    static byte[] Icon(int n)
    {
        using(var canvas=new Bitmap(n,n,PixelFormat.Format32bppArgb))
        using(var g=Graphics.FromImage(canvas))
        using(var stream=new MemoryStream())
        using(var outline=new GraphicsPath())
        using(var fill=new LinearGradientBrush(new PointF(4,0),new PointF(56,64),Color.FromArgb(13,174,143),Color.FromArgb(1,93,80)))
        using(var pen=new Pen(Color.White,5))
        {
            g.SmoothingMode=SmoothingMode.AntiAlias;g.PixelOffsetMode=PixelOffsetMode.HighQuality;
            g.ScaleTransform(n/64f,n/64f);
            outline.AddArc(1,1,32,32,180,90);outline.AddArc(31,1,32,32,270,90);
            outline.AddArc(31,31,32,32,0,90);outline.AddArc(1,31,32,32,90,90);outline.CloseFigure();
            g.FillPath(fill,outline);
            pen.LineJoin=LineJoin.Round;pen.StartCap=pen.EndCap=LineCap.Round;
            g.DrawLines(pen,new[]{new Point(15,20),new Point(26,31),new Point(15,42)});
            g.DrawLine(pen,30,44,43,44);
            g.DrawLine(pen,43,44,43,27);
            g.DrawEllipse(pen,37,15,12,12);
            canvas.Save(stream,ImageFormat.Png);
            return stream.ToArray();
        }
    }
    static void Main()
    {
        int[] sizes={16,24,32,48,64,128,256};
        using (var writer=new BinaryWriter(File.Create("Switch.ico")))
        {
            writer.Write((short)0);writer.Write((short)1);writer.Write((short)sizes.Length);
            var pixels=Array.ConvertAll(sizes,Icon);
            int offset=6+sizes.Length*16;
            for(int i=0;i<sizes.Length;i++)
            {
                writer.Write((byte)sizes[i]);writer.Write((byte)sizes[i]);writer.Write((short)0);
                writer.Write((short)1);writer.Write((short)32);writer.Write(pixels[i].Length);writer.Write(offset);
                offset+=pixels[i].Length;
            }
            foreach(var b in pixels)writer.Write(b);
        }
    }
}
